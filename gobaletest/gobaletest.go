// Package gobaletest runs a GoBale bot against an in-process fake Bale server, so bots can be tested without a network:
//
//	tt := gobaletest.New(t, func(b *gobale.Builder) { b.Owner(1) })
//	tt.Bot.On().Cmd("start").Do(func(c *gobale.Ctx) { c.Reply().Text("سلام").Buttons("ok", "ok").Go() })
//	tt.User(7).Says("/start").Presses("ok")
//	tt.ExpectText(7, "سلام")
package gobaletest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale/v2"
)

// Token is the bot token used by the fake bot
const Token = "123456:TESTTOKEN"

// Button is one inline button of a recorded message
type Button struct {
	Text     string
	Data     string
	URL      string
	WebApp   string
	Copy     string
	Style    string
	Disabled bool
}

// Msg is a message sent (and possibly edited or deleted) by the bot
type Msg struct {
	ID           int64
	Chat         int64
	Method       string
	Text         string
	Caption      string
	Buttons      [][]Button
	ReplyButtons [][]string
	MenuRemoved  bool
	Deleted      bool
	Edited       bool
	Params       map[string]any
}

// Content returns the text or the caption
func (m *Msg) Content() string {
	if m.Text != "" {
		return m.Text
	}
	return m.Caption
}

// HasButton reports whether an inline button carries the given callback data
func (m *Msg) HasButton(data string) bool {
	for _, row := range m.Buttons {
		for _, b := range row {
			if b.Data == data {
				return true
			}
		}
	}
	return false
}

// HasReplyButton reports whether a reply keyboard button carries label
func (m *Msg) HasReplyButton(label string) bool {
	for _, row := range m.ReplyButtons {
		for _, b := range row {
			if b == label {
				return true
			}
		}
	}
	return false
}

// ButtonData lists callback data of all inline buttons
func (m *Msg) ButtonData() []string {
	var out []string
	for _, row := range m.Buttons {
		for _, b := range row {
			if b.Data != "" {
				out = append(out, b.Data)
			}
		}
	}
	return out
}

// Call is one raw API call received by the fake server
type Call struct {
	Method string
	Params map[string]any
}

// T is a bot under test plus its fake Bale server
type T struct {
	tb  testing.TB
	Bot *gobale.Bot
	srv *httptest.Server

	mu     sync.Mutex
	msgs   []*Msg
	calls  []Call
	toasts []string
	stubs  map[string]string
	nextID int64
	nextUp int64
}

// New starts a fake server and builds a bot; opts customize the Builder (the logger is silent by default)
func New(tb testing.TB, opts ...func(*gobale.Builder)) *T {
	tb.Helper()
	t := &T{tb: tb, stubs: map[string]string{}}
	t.srv = httptest.NewServer(http.HandlerFunc(t.serve))
	b := gobale.New(Token).BaseURL(t.srv.URL).Quiet().Retries(0)
	for _, o := range opts {
		o(b)
	}
	t.Bot = b.MustGo()
	tb.Cleanup(func() {
		t.srv.Close()
		if c, ok := t.Bot.Store().(io.Closer); ok {
			_ = c.Close()
		}
	})
	return t
}

// Stub makes a method answer with a raw JSON envelope, e.g. {"ok":true,"result":{...}}
func (t *T) Stub(method, envelope string) {
	t.mu.Lock()
	t.stubs[method] = envelope
	t.mu.Unlock()
}

// StubError makes a method fail with a Bale error
func (t *T) StubError(method string, code int, description string) {
	b, _ := json.Marshal(map[string]any{"ok": false, "error_code": code, "description": description})
	t.Stub(method, string(b))
}

func chatOf(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case string:
		id, _ := strconv.ParseInt(n, 10, 64)
		return id
	}
	return 0
}

func parseButtons(markup any) [][]Button {
	var out [][]Button
	m, ok := markup.(map[string]any)
	if !ok {
		return nil
	}
	rows, _ := m["inline_keyboard"].([]any)
	for _, r := range rows {
		var row []Button
		for _, c := range r.([]any) {
			cm := c.(map[string]any)
			b := Button{}
			b.Text, _ = cm["text"].(string)
			b.Data, _ = cm["callback_data"].(string)
			b.URL, _ = cm["url"].(string)
			b.Style, _ = cm["style"].(string)
			if w, ok := cm["web_app"].(map[string]any); ok {
				b.WebApp, _ = w["url"].(string)
			}
			if w, ok := cm["copy_text"].(map[string]any); ok {
				b.Copy, _ = w["text"].(string)
			}
			_, b.Disabled = cm["disabled"]
			row = append(row, b)
		}
		out = append(out, row)
	}
	return out
}

func parseReplyButtons(markup any) ([][]string, bool) {
	m, ok := markup.(map[string]any)
	if !ok {
		return nil, false
	}
	if rm, _ := m["remove_keyboard"].(bool); rm {
		return nil, true
	}
	rows, ok := m["keyboard"].([]any)
	if !ok {
		return nil, false
	}
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		var row []string
		for _, c := range r.([]any) {
			switch item := c.(type) {
			case string:
				row = append(row, item)
			case map[string]any:
				if txt, _ := item["text"].(string); txt != "" {
					row = append(row, txt)
				}
			}
		}
		out = append(out, row)
	}
	return out, false
}

func (t *T) serve(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.URL.Path, "/")
	method := parts[len(parts)-1]
	params := map[string]any{}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		if err := r.ParseMultipartForm(64 << 20); err == nil && r.MultipartForm != nil {
			for k, v := range r.MultipartForm.Value {
				var parsed any
				if len(v) > 0 && (strings.HasPrefix(v[0], "{") || strings.HasPrefix(v[0], "[")) && json.Unmarshal([]byte(v[0]), &parsed) == nil {
					params[k] = parsed
				} else if len(v) > 0 {
					params[k] = v[0]
				}
			}
			for k := range r.MultipartForm.File {
				params[k] = "<upload>"
			}
		}
	} else {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &params)
	}
	t.mu.Lock()
	t.calls = append(t.calls, Call{Method: method, Params: params})
	stub, stubbed := t.stubs[method]
	t.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if stubbed {
		_, _ = w.Write([]byte(stub))
		return
	}
	result := t.handle(method, params)
	b, _ := json.Marshal(map[string]any{"ok": true, "result": result})
	_, _ = w.Write(b)
}

func (t *T) newMsg(method string, p map[string]any) *Msg {
	t.nextID++
	m := &Msg{ID: t.nextID, Chat: chatOf(p["chat_id"]), Method: method, Params: p}
	m.Text, _ = p["text"].(string)
	m.Caption, _ = p["caption"].(string)
	if m.Text == "" && method == "sendInvoice" {
		m.Text, _ = p["title"].(string)
	}
	m.Buttons = parseButtons(p["reply_markup"])
	m.ReplyButtons, m.MenuRemoved = parseReplyButtons(p["reply_markup"])
	t.msgs = append(t.msgs, m)
	return m
}

func msgJSON(m *Msg) map[string]any {
	out := map[string]any{"message_id": m.ID, "date": time.Now().Unix(), "chat": map[string]any{"id": m.Chat, "type": "private"}}
	if m.Text != "" {
		out["text"] = m.Text
	}
	return out
}

func (t *T) handle(method string, p map[string]any) any {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch method {
	case "getMe":
		return map[string]any{"id": 1, "is_bot": true, "first_name": "Test", "username": "test_bot"}
	case "sendMessage", "sendPhoto", "sendVideo", "sendAudio", "sendDocument", "sendVoice", "sendAnimation", "sendSticker",
		"sendLocation", "sendContact", "sendInvoice", "forwardMessage":
		return msgJSON(t.newMsg(method, p))
	case "copyMessage":
		return map[string]any{"message_id": t.newMsg(method, p).ID}
	case "sendMediaGroup":
		var out []any
		items, _ := p["media"].([]any)
		for range items {
			out = append(out, msgJSON(t.newMsg(method, p)))
		}
		return out
	case "editMessageText", "editMessageCaption", "editMessageReplyMarkup":
		id, _ := p["message_id"].(float64)
		chat := chatOf(p["chat_id"])
		for _, m := range t.msgs {
			if m.ID == int64(id) && m.Chat == chat {
				if v, ok := p["text"].(string); ok {
					m.Text = v
				}
				if v, ok := p["caption"].(string); ok {
					m.Caption = v
				}
				if mk, ok := p["reply_markup"]; ok {
					m.Buttons = parseButtons(mk)
				}
				m.Edited = true
				return msgJSON(m)
			}
		}
		return map[string]any{"message_id": int64(id), "date": time.Now().Unix(), "chat": map[string]any{"id": chat, "type": "private"}}
	case "deleteMessage":
		id, _ := p["message_id"].(float64)
		chat := chatOf(p["chat_id"])
		for _, m := range t.msgs {
			if m.ID == int64(id) && m.Chat == chat {
				m.Deleted = true
			}
		}
		return true
	case "answerCallbackQuery":
		if s, _ := p["text"].(string); s != "" {
			t.toasts = append(t.toasts, s)
		}
		return true
	case "getUpdates":
		return []any{}
	case "uploadStickerFile":
		return map[string]any{"file_id": "sticker-file", "file_unique_id": "sticker-file"}
	case "refundTransaction":
		return map[string]any{"id": "refund-1", "user_id": p["user_id"], "amount": p["amount"]}
	case "getWalletTransactions":
		return map[string]any{"records": []any{}}
	case "getWalletBalance":
		return map[string]any{"balance": 0, "currency": "IRR"}
	case "settlement":
		return map[string]any{"reference_id": "settlement-1", "currency": "IRR"}
	case "inquireSettlement":
		return map[string]any{"status": "pending", "reference_id": "settlement-1", "currency": "IRR"}
	case "setDailyCashout":
		return map[string]any{"enabled": p["enabled"]}
	}
	return true
}

// Sent returns every recorded bot message (including deleted ones, see Msg.Deleted)
func (t *T) Sent() []*Msg {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]*Msg(nil), t.msgs...)
}

// Chat returns the live (not deleted) messages of one chat in order
func (t *T) Chat(chat int64) []*Msg {
	var out []*Msg
	for _, m := range t.Sent() {
		if m.Chat == chat && !m.Deleted {
			out = append(out, m)
		}
	}
	return out
}

// Last returns the newest live message of a chat and fails the test when there is none
func (t *T) Last(chat int64) *Msg {
	t.tb.Helper()
	msgs := t.Chat(chat)
	if len(msgs) == 0 {
		t.tb.Fatalf("gobaletest: the bot sent nothing to chat %d", chat)
	}
	return msgs[len(msgs)-1]
}

// LastText is the text or caption of the newest live message
func (t *T) LastText(chat int64) string { t.tb.Helper(); return t.Last(chat).Content() }

// ExpectText fails unless some live message of the chat contains substr
func (t *T) ExpectText(chat int64, substr string) {
	t.tb.Helper()
	var seen []string
	for _, m := range t.Chat(chat) {
		if strings.Contains(m.Content(), substr) {
			return
		}
		seen = append(seen, fmt.Sprintf("%q", m.Content()))
	}
	t.tb.Fatalf("gobaletest: no message in chat %d contains %q; messages: [%s]", chat, substr, strings.Join(seen, ", "))
}

// ExpectNothing fails when the bot sent any live message to the chat
func (t *T) ExpectNothing(chat int64) {
	t.tb.Helper()
	if msgs := t.Chat(chat); len(msgs) > 0 {
		t.tb.Fatalf("gobaletest: expected silence in chat %d, got %q", chat, msgs[len(msgs)-1].Content())
	}
}

// Replay feeds a recording made with gobale.Recorder through the bot and fails the test on a malformed line
func (t *T) Replay(r io.Reader) int {
	t.tb.Helper()
	n, err := t.Bot.Replay(r)
	if err != nil {
		t.tb.Fatalf("gobaletest: replay failed after %d updates: %v", n, err)
	}
	return n
}

// Calls returns raw API calls of one method
func (t *T) Calls(method string) []Call {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []Call
	for _, c := range t.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

// Toasts returns the texts of answerCallbackQuery calls
func (t *T) Toasts() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.toasts...)
}

// Reset forgets recorded messages, calls and toasts
func (t *T) Reset() {
	t.mu.Lock()
	t.msgs, t.calls, t.toasts = nil, nil, nil
	t.mu.Unlock()
}

// Actor is a simulated Bale user
type Actor struct {
	t     *T
	ID    int64
	chat  int64
	ctype string
	name  string
	lang  string
}

// User creates a simulated user talking to the bot in a private chat (chat id = user id)
func (t *T) User(id int64) *Actor {
	return &Actor{t: t, ID: id, chat: id, ctype: gobale.ChatPrivate, name: "User" + strconv.FormatInt(id, 10)}
}

// Name sets the first name
func (a *Actor) Name(n string) *Actor { c := *a; c.name = n; return &c }

// Lang sets the Bale language_code
func (a *Actor) Lang(code string) *Actor { c := *a; c.lang = code; return &c }

// InGroup moves the actor into a group chat
func (a *Actor) InGroup(chat int64) *Actor {
	c := *a
	c.chat, c.ctype = chat, gobale.ChatGroup
	return &c
}

func (a *Actor) user() *gobale.User {
	return &gobale.User{ID: a.ID, FirstName: a.name, LanguageCode: a.lang}
}

func (a *Actor) nextUpdateID() int64 {
	a.t.mu.Lock()
	defer a.t.mu.Unlock()
	a.t.nextUp++
	return a.t.nextUp
}

func (a *Actor) message(mut func(*gobale.Message)) *gobale.Message {
	a.t.mu.Lock()
	a.t.nextID++
	id := a.t.nextID
	a.t.mu.Unlock()
	m := &gobale.Message{MessageID: id, Date: time.Now().Unix(), Chat: gobale.Chat{ID: a.chat, Type: a.ctype}, From: a.user()}
	mut(m)
	return m
}

// Sends feeds any update through the bot synchronously
func (a *Actor) Sends(u *gobale.Update) *Actor {
	if u.UpdateID == 0 {
		u.UpdateID = a.nextUpdateID()
	}
	a.t.Bot.Process(u)
	return a
}

func (a *Actor) sendMsg(mut func(*gobale.Message)) *Actor {
	return a.Sends(&gobale.Update{Message: a.message(mut)})
}

// Says sends a text message
func (a *Actor) Says(text string) *Actor {
	return a.sendMsg(func(m *gobale.Message) { m.Text = text })
}

// SaysPhoto sends a photo with a caption
func (a *Actor) SaysPhoto(fileID, caption string) *Actor {
	return a.sendMsg(func(m *gobale.Message) {
		m.Photo = []gobale.PhotoSize{{FileID: fileID, Width: 100, Height: 100}}
		m.Caption = caption
	})
}

// SharesContact shares the actor's own phone number
func (a *Actor) SharesContact(phone string) *Actor {
	return a.sendMsg(func(m *gobale.Message) {
		m.Contact = &gobale.Contact{PhoneNumber: phone, FirstName: a.name, UserID: a.ID}
	})
}

// SharesLocation shares a map point
func (a *Actor) SharesLocation(lat, lon float64) *Actor {
	return a.sendMsg(func(m *gobale.Message) { m.Location = &gobale.Location{Latitude: lat, Longitude: lon} })
}

// TapsMenu taps a reply keyboard button from the latest active reply menu in this chat
func (a *Actor) TapsMenu(label string) *Actor {
	a.t.tb.Helper()
	msgs := a.t.Chat(a.chat)
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].MenuRemoved {
			break
		}
		if len(msgs[i].ReplyButtons) == 0 {
			continue
		}
		for _, row := range msgs[i].ReplyButtons {
			for _, btn := range row {
				if btn == label {
					return a.Says(label)
				}
			}
		}
		a.t.tb.Fatalf("gobaletest: no reply button %q in chat %d; available: %v", label, a.chat, msgs[i].ReplyButtons)
		return a
	}
	a.t.tb.Fatalf("gobaletest: no active reply menu in chat %d", a.chat)
	return a
}

// Presses taps the inline button with the given callback data on the newest message that has it
func (a *Actor) Presses(data string) *Actor {
	a.t.tb.Helper()
	return a.press(func(b Button) bool { return b.Data == data }, "data "+strconv.Quote(data))
}

// PressesLabel taps the inline button with the given label
func (a *Actor) PressesLabel(label string) *Actor {
	a.t.tb.Helper()
	return a.press(func(b Button) bool { return b.Text == label }, "label "+strconv.Quote(label))
}

func (a *Actor) press(match func(Button) bool, what string) *Actor {
	a.t.tb.Helper()
	msgs := a.t.Chat(a.chat)
	for i := len(msgs) - 1; i >= 0; i-- {
		for _, row := range msgs[i].Buttons {
			for _, b := range row {
				if !match(b) || b.Disabled {
					continue
				}
				m := msgs[i]
				a.t.mu.Lock()
				a.t.nextUp++
				cbID := "2" + strconv.FormatInt(a.t.nextUp, 10)
				a.t.mu.Unlock()
				gm := &gobale.Message{MessageID: m.ID, Date: time.Now().Unix(), Chat: gobale.Chat{ID: a.chat, Type: a.ctype}, Text: m.Text, Caption: m.Caption}
				switch m.Method {
				case "sendPhoto":
					gm.Photo = []gobale.PhotoSize{{FileID: "p"}}
				case "sendVideo":
					gm.Video = &gobale.Video{FileID: "v"}
				case "sendAudio":
					gm.Audio = &gobale.Audio{FileID: "a"}
				case "sendVoice":
					gm.Voice = &gobale.Voice{FileID: "vo"}
				case "sendDocument":
					gm.Document = &gobale.Document{FileID: "d"}
				case "sendAnimation":
					gm.Animation = &gobale.Animation{FileID: "an"}
				case "sendSticker":
					gm.Sticker = &gobale.Sticker{FileID: "s"}
				}
				return a.Sends(&gobale.Update{CallbackQuery: &gobale.CallbackQuery{ID: cbID, From: *a.user(), Message: gm, Data: b.Data}})
			}
		}
	}
	var have []string
	for _, m := range msgs {
		have = append(have, m.ButtonData()...)
	}
	a.t.tb.Fatalf("gobaletest: no button with %s in chat %d; available data: %v", what, a.chat, have)
	return a
}

// Pays simulates the wallet flow: a pre-checkout query followed by the successful payment message
func (a *Actor) Pays(payload string, amount int64) *Actor {
	a.Sends(&gobale.Update{PreCheckoutQuery: &gobale.PreCheckoutQuery{
		ID: "pc" + strconv.FormatInt(a.nextUpdateID(), 10), From: *a.user(), Currency: "IRR", TotalAmount: amount, InvoicePayload: payload,
	}})
	return a.sendMsg(func(m *gobale.Message) {
		m.SuccessfulPayment = &gobale.SuccessfulPayment{
			Currency: "IRR", TotalAmount: amount, InvoicePayload: payload,
			TelegramPaymentChargeID: "tg" + strconv.FormatInt(m.MessageID, 10), ProviderPaymentChargeID: "prov" + strconv.FormatInt(m.MessageID, 10),
		}
	})
}

// SignInitData builds valid mini app initData for the fake bot token
func SignInitData(token string, user gobale.WebAppUser, authDate time.Time) string {
	u, _ := json.Marshal(user)
	vals := url.Values{"auth_date": {strconv.FormatInt(authDate.Unix(), 10)}, "query_id": {"test-query"}, "user": {string(u)}}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = k + "=" + vals.Get(k)
	}
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	secret.Write([]byte(token))
	mac := hmac.New(sha256.New, secret.Sum(nil))
	mac.Write([]byte(strings.Join(lines, "\n")))
	vals.Set("hash", hex.EncodeToString(mac.Sum(nil)))
	return vals.Encode()
}

// InitData builds valid initData for this bot
func (t *T) InitData(user gobale.WebAppUser) string { return SignInitData(Token, user, time.Now()) }

// ---- Safir fake server ----

// SafirCall records one message sent through SafirT
type SafirCall struct {
	RequestID string
	BotID     int64
	Phone     string
	Text      string
	FileID    string
	OTP       string
	Template  string
	Fields    map[string]string
	Secure    bool
	Raw       map[string]any
}

type safirStub struct {
	code int
	desc string
}

// SafirT is an offline fake Safir server paired with a *gobale.Safir client
type SafirT struct {
	tb     testing.TB
	Safir  *gobale.Safir
	srv    *httptest.Server
	mu     sync.Mutex
	calls  []SafirCall
	stubs  map[string]safirStub
	nextID int64
}

// NewSafir starts a fake Safir server (default botID 1)
func NewSafir(tb testing.TB, botID ...int64) *SafirT {
	tb.Helper()
	bid := int64(1)
	if len(botID) > 0 && botID[0] != 0 {
		bid = botID[0]
	}
	st := &SafirT{tb: tb, stubs: map[string]safirStub{}}
	st.srv = httptest.NewServer(http.HandlerFunc(st.serve))
	st.Safir = gobale.NewSafir("TEST-SAFIR-KEY", bid).BaseURL(st.srv.URL)
	tb.Cleanup(st.srv.Close)
	return st
}

// StubError makes sends to phone fail with a Safir error code (empty phone applies to all numbers)
func (s *SafirT) StubError(phone string, code int, description string) {
	if phone != "" {
		if norm, err := gobale.NormalizePhone(phone); err == nil {
			phone = norm
		}
	}
	s.mu.Lock()
	s.stubs[phone] = safirStub{code: code, desc: description}
	s.mu.Unlock()
}

func (s *SafirT) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if strings.HasSuffix(r.URL.Path, "/upload_file") {
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.nextID++
		fid := "safir_file_" + strconv.FormatInt(s.nextID, 10)
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"file_id": fid})
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	c := SafirCall{Raw: body}
	c.RequestID, _ = body["request_id"].(string)
	if bid, ok := body["bot_id"].(float64); ok {
		c.BotID = int64(bid)
	}
	c.Phone, _ = body["phone_number"].(string)
	if md, ok := body["message_data"].(map[string]any); ok {
		c.Secure, _ = md["is_secure"].(bool)
		if otp, ok := md["otp_message"].(map[string]any); ok {
			c.OTP, _ = otp["otp"].(string)
		}
		if tpl, ok := md["template_message"].(map[string]any); ok {
			c.Template, _ = tpl["template_id"].(string)
			if fs, ok := tpl["text_fields"].(map[string]any); ok {
				c.Fields = map[string]string{}
				for k, v := range fs {
					c.Fields[k], _ = v.(string)
				}
			}
		}
		if msg, ok := md["message"].(map[string]any); ok {
			c.Text, _ = msg["text"].(string)
			c.FileID, _ = msg["file_id"].(string)
		}
	}

	s.mu.Lock()
	s.calls = append(s.calls, c)
	stub, hasStub := s.stubs[c.Phone]
	if !hasStub {
		stub, hasStub = s.stubs[""]
	}
	s.nextID++
	mid := "safir_msg_" + strconv.FormatInt(s.nextID, 10)
	s.mu.Unlock()

	if hasStub {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error_data": []map[string]any{{"phone_number": c.Phone, "code": stub.code, "description": stub.desc}},
		})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"message_id": mid, "error_data": nil})
}

// Calls returns all recorded Safir sends
func (s *SafirT) Calls() []SafirCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]SafirCall(nil), s.calls...)
}

// Last returns the newest Safir call or fails the test when none exist
func (s *SafirT) Last() *SafirCall {
	s.tb.Helper()
	calls := s.Calls()
	if len(calls) == 0 {
		s.tb.Fatal("gobaletest: no Safir calls recorded")
	}
	return &calls[len(calls)-1]
}

// Reset clears recorded Safir calls and stubs
func (s *SafirT) Reset() {
	s.mu.Lock()
	s.calls = nil
	s.stubs = map[string]safirStub{}
	s.mu.Unlock()
}
