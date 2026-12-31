package gobale

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// DefaultBaseURL is the Bale bot API host
const DefaultBaseURL = "https://tapi.bale.ai"

// transport owns HTTP concerns: encoding, retries, rate limiting and token hygiene
type transport struct {
	token   string
	base    string
	hc      *http.Client
	retries int
	timeout time.Duration
	limiter *rateLimiter
	log     *slog.Logger
	obs     Observer
	brk     *breaker
	chatLim *chatLimiter
}

type apiEnvelope struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	Description string          `json:"description"`
	ErrorCode   int             `json:"error_code"`
	Parameters  *struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

func (t *transport) endpoint(method string, business bool) string {
	if business {
		return t.base + "/business/bot" + t.token + "/" + method
	}
	return t.base + "/bot" + t.token + "/" + method
}

// fileURL builds the download link for a file_path returned by getFile
func (t *transport) fileURL(path string) string {
	return t.base + "/file/bot" + t.token + "/" + strings.TrimPrefix(path, "/")
}

// scrub removes the bot token from error text while keeping errors.Is working
func (t *transport) scrub(err error) error {
	if err == nil || t.token == "" || !strings.Contains(err.Error(), t.token) {
		return err
	}
	// rebuild *url.Error so errors.As (net.Error, Timeout) keeps working without exposing the token
	if ue, ok := err.(*url.Error); ok {
		return &url.Error{Op: ue.Op, URL: t.redact(ue.URL), Err: t.scrub(ue.Err)}
	}
	return &scrubbedError{msg: t.redact(err.Error()), cause: err}
}

func (t *transport) redact(s string) string { return strings.ReplaceAll(s, t.token, "<token>") }

// scrubbedError hides the original text; it matches the cause with errors.Is but never unwraps to it
type scrubbedError struct {
	msg   string
	cause error
}

func (e *scrubbedError) Error() string        { return e.msg }
func (e *scrubbedError) Is(target error) bool { return errors.Is(e.cause, target) }

// call executes a method with retry handling for rate limits and transient failures
func (t *transport) call(ctx context.Context, method string, params map[string]any, business bool, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	for attempt := 0; ; attempt++ {
		if !t.brk.allow() {
			return ErrCircuitOpen
		}
		began := time.Now()
		err := t.once(ctx, method, params, business, out)
		if err == nil || ctx.Err() == nil { // a caller that gave up says nothing about Bale
			t.brk.record(err)
		}
		if t.obs != nil {
			if co, ok := t.obs.(ContextObserver); ok {
				co.ObserveAPIContext(ctx, method, time.Since(began), err)
			} else {
				t.obs.ObserveAPI(method, time.Since(began), err)
			}
		}
		if t.log.Enabled(ctx, slog.LevelDebug) {
			t.log.Debug("api call", "method", method, "took", time.Since(began).Round(time.Millisecond), "attempt", attempt+1, "err", err)
		}
		if err == nil {
			return nil
		}
		wait, ok := t.retryDelay(method, err, attempt)
		if !ok || ctx.Err() != nil || hasSingleUse(params) {
			return err
		}
		t.log.Debug("retrying call", "method", method, "attempt", attempt+1, "wait", wait)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func (t *transport) retryDelay(method string, err error, attempt int) (time.Duration, bool) {
	if attempt >= t.retries {
		return 0, false
	}
	if ae, ok := IsAPIError(err); ok {
		switch {
		case ae.Code == 429:
			d := time.Duration(ae.RetryAfter) * time.Second
			if d <= 0 {
				d = time.Second
			}
			return min(d, 60*time.Second), true
		case ae.Code >= 500 && isSafeMethod(method):
			return backoff(attempt), true
		}
		return 0, false
	}
	// a cancelled caller is never retried; a per-attempt timeout is retried for idempotent calls only
	if errors.Is(err, context.Canceled) || errors.Is(err, ErrReaderConsumed) {
		return 0, false
	}
	// network level failure: only idempotent calls are retried to avoid duplicate sends
	if isSafeMethod(method) {
		return backoff(attempt), true
	}
	return 0, false
}

func isSafeMethod(m string) bool {
	return strings.HasPrefix(m, "get") || strings.HasPrefix(m, "inquire") || m == "answerCallbackQuery" || m == "deleteWebhook" || m == "setWebhook"
}

func backoff(attempt int) time.Duration {
	return min(500*time.Millisecond<<attempt, 10*time.Second)
}

func (t *transport) once(ctx context.Context, method string, params map[string]any, business bool, out any) error {
	if t.chatLim != nil {
		if key, ok := chatKey(method, params); ok {
			if err := t.chatLim.wait(ctx, key); err != nil {
				return err
			}
		}
	}
	if err := t.limiter.wait(ctx); err != nil {
		return err
	}
	timeout := t.timeout
	if method == "getUpdates" {
		if s, ok := params["timeout"].(int); ok {
			timeout = time.Duration(s)*time.Second + 15*time.Second
		}
	}
	uploads := uploadKeys(params)
	if len(uploads) > 0 {
		timeout = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var body io.Reader
	var contentType string
	var werr chan error
	if len(uploads) > 0 {
		pr, pw := io.Pipe()
		mw := multipart.NewWriter(pw)
		werr = make(chan error, 1)
		go func() {
			err := writeMultipart(mw, params)
			if cerr := mw.Close(); err == nil {
				err = cerr
			}
			_ = pw.CloseWithError(err)
			werr <- err
		}()
		body, contentType = pr, mw.FormDataContentType()
		defer pr.Close()
	} else {
		buf, err := json.Marshal(params)
		if err != nil {
			return err
		}
		body, contentType = bytes.NewReader(buf), "application/json"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint(method, business), body)
	if err != nil {
		return t.scrub(err)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := t.hc.Do(req)
	if err != nil {
		if werr != nil {
			if e := <-werr; e != nil && !errors.Is(e, io.ErrClosedPipe) {
				return t.scrub(e)
			}
		}
		return t.scrub(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return t.scrub(err)
	}
	var env apiEnvelope
	if jerr := json.Unmarshal(raw, &env); jerr != nil {
		return &APIError{Method: method, Code: resp.StatusCode, Description: http.StatusText(resp.StatusCode)}
	}
	if !env.OK {
		ae := &APIError{Method: method, Code: env.ErrorCode, Description: env.Description}
		if ae.Code == 0 {
			ae.Code = resp.StatusCode
		}
		if env.Parameters != nil {
			ae.RetryAfter = env.Parameters.RetryAfter
		}
		return ae
	}
	if out != nil && len(env.Result) > 0 {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return fmt.Errorf("gobale: decode %s result: %w", method, err)
		}
	}
	return nil
}

// hasSingleUse reports an upload that cannot be sent a second time
func hasSingleUse(params map[string]any) bool {
	for _, v := range params {
		if f, ok := v.(InputFile); ok && f.used != nil {
			return true
		}
	}
	return false
}

// uploadKeys lists params that must travel as multipart file parts
func uploadKeys(params map[string]any) []string {
	var keys []string
	for k, v := range params {
		if f, ok := v.(InputFile); ok && f.kind == fileUpload {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

func writeMultipart(mw *multipart.Writer, params map[string]any) error {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch v := params[k].(type) {
		case nil:
		case InputFile:
			if v.kind != fileUpload {
				if err := mw.WriteField(k, v.value); err != nil {
					return err
				}
				continue
			}
			rc, err := v.open()
			if err != nil {
				return err
			}
			h := make(textproto.MIMEHeader)
			h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, k, v.name))
			h.Set("Content-Type", "application/octet-stream")
			part, err := mw.CreatePart(h)
			if err != nil {
				rc.Close()
				return err
			}
			_, err = io.Copy(part, rc)
			rc.Close()
			if err != nil {
				return err
			}
		case string:
			if err := mw.WriteField(k, v); err != nil {
				return err
			}
		case bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
			if err := mw.WriteField(k, fmt.Sprint(v)); err != nil {
				return err
			}
		default:
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			if err := mw.WriteField(k, string(b)); err != nil {
				return err
			}
		}
	}
	return nil
}

// rateLimiter spaces requests evenly to stay below a global requests-per-second cap
type rateLimiter struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
}

func newRateLimiter(perSecond float64) *rateLimiter {
	if perSecond <= 0 {
		return nil
	}
	return &rateLimiter{interval: time.Duration(float64(time.Second) / perSecond)}
}

func (r *rateLimiter) wait(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	now := time.Now()
	if r.next.Before(now) {
		r.next = now
	}
	at := r.next
	r.next = r.next.Add(r.interval)
	r.mu.Unlock()
	d := time.Until(at)
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
