package gobale

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// SafirBaseURL is the Safir messaging service host
const SafirBaseURL = "https://safir.bale.ai"

// MaxSafirUpload is the maximum file size accepted by Safir upload_file (500MB)
const MaxSafirUpload int64 = 500 << 20

// Safir error codes
const (
	SafirInternal      = 2
	SafirRateLimit     = 3
	SafirInvalidInput  = 4
	SafirInvalidPhone  = 8
	SafirNotBaleUser   = 17
	SafirNoCredit      = 20
	SafirContactsLimit = 21
)

// SafirError is a per-number error reported by Safir
type SafirError struct {
	Phone       string
	Code        int
	Description string
}

func (e *SafirError) Error() string {
	return fmt.Sprintf("safir error %d (%s): %s", e.Code, e.Phone, e.Description)
}

// IsSafirCode reports whether err is a SafirError with the given code
func IsSafirCode(err error, code int) bool {
	var se *SafirError
	return errors.As(err, &se) && se.Code == code
}

// Safir sends messages to phone numbers through the Safir service; it does not need a bot token
type Safir struct {
	key   string
	botID int64
	base  string
	hc    *http.Client
}

// NewSafir creates a client from the organization api access key and the sender bot id
func NewSafir(apiKey string, botID int64) *Safir {
	return &Safir{key: apiKey, botID: botID, base: SafirBaseURL, hc: &http.Client{Timeout: 30 * time.Second}}
}

// BaseURL overrides the service host
func (s *Safir) BaseURL(u string) *Safir {
	s.base = strings.TrimRight(u, "/")
	return s
}

// HTTPClient supplies a custom http client
func (s *Safir) HTTPClient(c *http.Client) *Safir {
	s.hc = c
	return s
}

// Safir returns the Safir client configured on the builder
func (b *Bot) Safir() *Safir {
	if b.safir == nil {
		return &Safir{}
	}
	return b.safir
}

type safirButton struct {
	Text     string      `json:"text"`
	URL      string      `json:"url,omitempty"`
	WebApp   *WebAppInfo `json:"web_app,omitempty"`
	CopyText string      `json:"copy_text,omitempty"`
}

// SafirMsg composes one Safir message
type SafirMsg struct {
	s         *Safir
	ctx       context.Context
	phone     string
	requestID string
	text      string
	fileID    string
	copyText  string
	otp       string
	tmplID    string
	fields    map[string]string
	secure    bool
	rows      [][]safirButton
}

// To starts a message for a phone number in any common Iranian notation
func (s *Safir) To(phone string) *SafirMsg {
	return &SafirMsg{s: s, ctx: context.Background(), phone: phone}
}

// Context sets the request context
func (m *SafirMsg) Context(ctx context.Context) *SafirMsg {
	if ctx != nil {
		m.ctx = ctx
	}
	return m
}

// Text sets the message text or the caption of a file
func (m *SafirMsg) Text(t string) *SafirMsg {
	m.text = t
	return m
}

// File attaches an uploaded file id
func (m *SafirMsg) File(fileID string) *SafirMsg {
	m.fileID = fileID
	return m
}

// CopyText adds a copy button for the given value
func (m *SafirMsg) CopyText(v string) *SafirMsg {
	m.copyText = v
	return m
}

// OTP sends a one-time password message (digits only)
func (m *SafirMsg) OTP(code string) *SafirMsg {
	m.otp = code
	return m
}

// Template sends an approved template with its field values
func (m *SafirMsg) Template(id string, fields map[string]string) *SafirMsg {
	m.tmplID, m.fields = id, fields
	return m
}

// Secure protects the message with a password
func (m *SafirMsg) Secure() *SafirMsg {
	m.secure = true
	return m
}

// RequestID sets the idempotency key; a random one is used by default
func (m *SafirMsg) RequestID(id string) *SafirMsg {
	m.requestID = id
	return m
}

// Link adds a row with a URL button
func (m *SafirMsg) Link(text, url string) *SafirMsg {
	m.rows = append(m.rows, []safirButton{{Text: text, URL: url}})
	return m
}

// MiniApp adds a row with a mini app button
func (m *SafirMsg) MiniApp(text, url string) *SafirMsg {
	m.rows = append(m.rows, []safirButton{{Text: text, WebApp: &WebAppInfo{URL: url}}})
	return m
}

// CopyButton adds a row with a copy button
func (m *SafirMsg) CopyButton(text, value string) *SafirMsg {
	m.rows = append(m.rows, []safirButton{{Text: text, CopyText: value}})
	return m
}

// SafirResult is a successful send
type SafirResult struct {
	MessageID string
}

type safirResp struct {
	MessageID string          `json:"message_id"`
	ErrorData json.RawMessage `json:"error_data"`
	Error     json.RawMessage `json:"error"`
	FileID    string          `json:"file_id"`
}

func parseSafirErrors(raw json.RawMessage, phone string) error {
	s := bytes.TrimSpace(raw)
	if len(s) == 0 || string(s) == "null" {
		return nil
	}
	type info struct {
		Phone       string `json:"phone_number"`
		Code        int    `json:"code"`
		Description string `json:"description"`
	}
	var list []info
	if json.Unmarshal(s, &list) != nil {
		var one info
		if json.Unmarshal(s, &one) != nil {
			return fmt.Errorf("safir: %s", s)
		}
		list = []info{one}
	}
	if len(list) == 0 {
		return nil
	}
	e := list[0]
	if e.Phone == "" {
		e.Phone = phone
	}
	return &SafirError{Phone: e.Phone, Code: e.Code, Description: e.Description}
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (m *SafirMsg) body() (map[string]any, error) {
	if m.s == nil || m.s.key == "" || m.s.botID == 0 {
		return nil, errors.New("gobale: safir is not configured (api key and bot id required)")
	}
	phone, err := NormalizePhone(m.phone)
	if err != nil {
		return nil, err
	}
	data := map[string]any{}
	if m.secure {
		data["is_secure"] = true
	}
	switch {
	case m.otp != "":
		otp := ToEnDigits(strings.TrimSpace(m.otp))
		if !isDigitsOnly(otp) {
			return nil, errors.New("gobale: safir OTP must contain digits only")
		}
		data["otp_message"] = map[string]any{"otp": otp}
	case m.tmplID != "":
		data["template_message"] = map[string]any{"template_id": m.tmplID, "text_fields": m.fields}
	default:
		msg := map[string]any{}
		if m.text != "" {
			msg["text"] = m.text
		}
		if m.fileID != "" {
			msg["file_id"] = m.fileID
		}
		if m.copyText != "" {
			msg["copy_text"] = m.copyText
		}
		if len(m.rows) > 0 {
			msg["reply_markup"] = map[string]any{"inline_keyboard": m.rows}
		}
		if len(msg) == 0 {
			return nil, ErrEmptyMessage
		}
		data["message"] = msg
	}
	id := m.requestID
	if id == "" {
		b := make([]byte, 12)
		_, _ = rand.Read(b)
		id = hex.EncodeToString(b)
	}
	m.requestID = id
	return map[string]any{"request_id": id, "bot_id": m.s.botID, "phone_number": phone, "message_data": data}, nil
}

// Go sends the message; transient failures are retried once with the same request id
func (m *SafirMsg) Go() (*SafirResult, error) {
	body, err := m.body()
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(body)
	var resp safirResp
	var code int
	for attempt := 0; ; attempt++ {
		code, err = m.s.do(m.ctx, "/api/v3/send_message", "application/json", bytes.NewReader(raw), &resp)
		if err == nil && code < 500 {
			break
		}
		if attempt >= 1 {
			if err == nil {
				if e := parseSafirErrors(resp.ErrorData, m.phone); e != nil {
					return nil, e
				}
				if e := parseSafirErrors(resp.Error, m.phone); e != nil {
					return nil, e
				}
				err = fmt.Errorf("safir: http %d", code)
			}
			return nil, err
		}
		select {
		case <-m.ctx.Done():
			return nil, m.ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	if e := parseSafirErrors(resp.ErrorData, m.phone); e != nil {
		return nil, e
	}
	if e := parseSafirErrors(resp.Error, m.phone); e != nil {
		return nil, e
	}
	if code >= 400 {
		return nil, fmt.Errorf("safir: http %d", code)
	}
	return &SafirResult{MessageID: resp.MessageID}, nil
}

func (s *Safir) do(ctx context.Context, path, ctype string, body io.Reader, out *safirResp) (int, error) {
	base := s.base
	if base == "" {
		base = SafirBaseURL
	}
	hc := s.hc
	if hc == nil {
		hc = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("api-access-key", s.key)
	resp, err := hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	*out = safirResp{}
	_ = json.Unmarshal(raw, out)
	return resp.StatusCode, nil
}

// Upload stores a file (up to 500MB) and returns the id to attach with File()
func (s *Safir) Upload(file InputFile) (string, error) {
	return s.UploadContext(context.Background(), file)
}

// UploadContext stores a file (up to 500MB) with a caller context
func (s *Safir) UploadContext(ctx context.Context, file InputFile) (string, error) {
	if s == nil || s.key == "" {
		return "", errors.New("gobale: safir is not configured (api key required)")
	}
	if file.kind != fileUpload {
		return "", errors.New("gobale: safir upload needs FilePath, FileBytes or FileReader")
	}
	if err := file.checkSize(MaxSafirUpload); err != nil {
		return "", err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rc, err := file.open()
	if err != nil {
		return "", err
	}
	name := file.name
	if name == "" {
		name = "file"
	}
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	werr := make(chan error, 1)
	go func() {
		defer rc.Close()
		part, err := mw.CreateFormFile("file", name)
		if err == nil {
			_, err = io.Copy(part, rc)
		}
		if cerr := mw.Close(); err == nil {
			err = cerr
		}
		_ = pw.CloseWithError(err)
		werr <- err
	}()
	defer pr.Close()

	var resp safirResp
	code, err := s.do(ctx, "/api/v3/upload_file", mw.FormDataContentType(), pr, &resp)
	if err != nil {
		if e := <-werr; e != nil && !errors.Is(e, io.ErrClosedPipe) {
			return "", e
		}
		return "", err
	}
	if e := parseSafirErrors(resp.Error, ""); e != nil {
		return "", e
	}
	if e := parseSafirErrors(resp.ErrorData, ""); e != nil {
		return "", e
	}
	if resp.FileID == "" {
		return "", fmt.Errorf("safir: upload failed (http %d)", code)
	}
	return resp.FileID, nil
}
