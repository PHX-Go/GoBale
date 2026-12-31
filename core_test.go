package gobale

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBuilderValidatesToken(t *testing.T) {
	if _, err := New("bad").Go(); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("want ErrInvalidToken, got %v", err)
	}
	if _, err := New(testToken).Go(); err != nil {
		t.Fatal(err)
	}
}

func TestSendTextAndButtons(t *testing.T) {
	f, b := newFake(t)
	f.results["sendMessage"] = okMsg
	m, err := b.Send(1).Text("سلام").Buttons("بله", "yes", Btn("حذف").Data("del:1").Danger()).Grid(2, "a", "a", "b", "b", "c", "c").Go()
	if err != nil || m.MessageID != 7 {
		t.Fatalf("send: %v %+v", err, m)
	}
	rm := f.last("sendMessage").Body["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	if len(rm) != 3 || len(rm[0].([]any)) != 2 || len(rm[2].([]any)) != 1 {
		t.Fatalf("bad keyboard %v", rm)
	}
	if rm[0].([]any)[1].(map[string]any)["style"] != "danger" {
		t.Fatal("style lost")
	}
}

func TestLongTextSplit(t *testing.T) {
	f, b := newFake(t)
	f.results["sendMessage"] = okMsg
	long := strings.Repeat("خط\n", 3000)
	if _, err := b.Send(1).Text(long).Buttons("x", "y").Go(); err != nil {
		t.Fatal(err)
	}
	if f.count("sendMessage") < 2 {
		t.Fatal("expected split")
	}
	// only the final chunk carries the keyboard
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, c := range f.calls {
		_, has := c.Body["reply_markup"]
		if has != (i == len(f.calls)-1) {
			t.Fatalf("chunk %d markup=%v", i, has)
		}
		if n := len([]rune(c.Body["text"].(string))); n > MaxTextLength {
			t.Fatalf("chunk too long %d", n)
		}
	}
}

func TestCallbackDataLimit(t *testing.T) {
	_, b := newFake(t)
	_, err := b.Send(1).Text("x").Buttons("a", strings.Repeat("z", 65)).Go()
	if !errors.Is(err, ErrCallbackDataTooLong) {
		t.Fatalf("got %v", err)
	}
}

func TestUploadIsMultipartAndSizeChecked(t *testing.T) {
	f, b := newFake(t)
	f.results["sendDocument"] = okMsg
	f.results["sendPhoto"] = okMsg
	p := filepath.Join(t.TempDir(), "a.txt")
	_ = os.WriteFile(p, []byte("hello"), 0o600)
	if _, err := b.Send(1).Doc(FilePath(p)).Caption("cap").Go(); err != nil {
		t.Fatal(err)
	}
	c := f.last("sendDocument")
	if !strings.HasPrefix(c.Ctype, "multipart/form-data") || !strings.Contains(c.Raw, "hello") || !strings.Contains(c.Raw, "cap") {
		t.Fatalf("not multipart: %s", c.Ctype)
	}
	big := FileBytes("x", make([]byte, MaxPhotoUpload+1))
	if _, err := b.Send(1).Photo(big).Go(); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("got %v", err)
	}
	// file ids and urls stay JSON
	f.results["sendPhoto"] = okMsg
	if _, err := b.Send(1).Photo("https://x.y/a.jpg").Go(); err != nil {
		t.Fatal(err)
	}
	if f.last("sendPhoto").Body["photo"] != "https://x.y/a.jpg" {
		t.Fatal("url not passed")
	}
}

func TestAPIErrorAndRetryOn429(t *testing.T) {
	f, b := newFake(t)
	f.results["sendMessage"] = `{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":0}}`
	_, err := b.Send(1).Text("x").Go()
	if !IsRateLimited(err) {
		t.Fatalf("got %v", err)
	}
	if f.count("sendMessage") != 3 {
		t.Fatalf("want 3 attempts, got %d", f.count("sendMessage"))
	}
}

func TestTokenIsScrubbed(t *testing.T) {
	b := New(testToken).BaseURL("http://127.0.0.1:1").Retries(0).MustGo()
	_, err := b.Send(1).Text("x").Go()
	if err == nil || strings.Contains(err.Error(), "TESTTOKEN") {
		t.Fatalf("token leaked: %v", err)
	}
}

func TestRoutingAndParams(t *testing.T) {
	f, b := newFake(t)
	f.results["sendMessage"] = okMsg
	var got []string
	b.On().Cmd("start", "go").Do(func(c *Ctx) { got = append(got, "start:"+c.StartParam()) })
	b.On().Text("منو").Do(func(c *Ctx) { got = append(got, "text") })
	b.On().Regex(`^order (?P<id>\d+)$`).Do(func(c *Ctx) { got = append(got, "re:"+c.Param("id")) })
	b.On().Callback("buy:{id}").Do(func(c *Ctx) { got = append(got, "buy:"+c.Param("id")) })
	b.On().Callback("page:*").Do(func(c *Ctx) { got = append(got, "page:"+c.ParamAt(0)) })
	b.On().Callback("home").Do(func(c *Ctx) { got = append(got, "home") })
	b.On().Photo().Do(func(c *Ctx) { got = append(got, "photo") })
	b.On().Msg().Do(func(c *Ctx) { got = append(got, "any") })

	run(b, msgUpdate(1, "/start ref42"))
	run(b, msgUpdate(1, "/go"))
	run(b, msgUpdate(1, "منو"))
	run(b, msgUpdate(1, "order 55"))
	run(b, msgUpdate(1, "random"))
	for _, d := range []string{"buy:9", "page:3", "home"} {
		run(b, &Update{CallbackQuery: &CallbackQuery{ID: "2x", Data: d, Message: &Message{MessageID: 1, Chat: Chat{ID: 1}}}})
	}
	ph := msgUpdate(1, "")
	ph.Message.Photo = []PhotoSize{{FileID: "p"}}
	run(b, ph)

	want := "start:ref42,start:,text,re:55,any,buy:9,page:3,home,photo"
	if strings.Join(got, ",") != want {
		t.Fatalf("\n got %v\nwant %s", got, want)
	}
	// every callback is auto answered
	if f.count("answerCallbackQuery") != 3 {
		t.Fatalf("auto answer count %d", f.count("answerCallbackQuery"))
	}
}

func TestCommandForOtherBotIgnored(t *testing.T) {
	_, b := newFake(t)
	b.me = &User{Username: "my_bot"}
	hit := 0
	b.On().Cmd("x").Do(func(c *Ctx) { hit++ })
	run(b, msgUpdate(1, "/x@other_bot"))
	run(b, msgUpdate(1, "/x@My_Bot"))
	if hit != 1 {
		t.Fatalf("hit=%d", hit)
	}
}

func TestMiddlewareOrderAbortAndGuards(t *testing.T) {
	_, b := newFake(t)
	var order []string
	b.On().Use(func(c *Ctx) { order = append(order, "g1"); c.Next(); order = append(order, "g1-end") })
	grp := b.On().Group(func(c *Ctx) { order = append(order, "grp"); c.Next() })
	grp.Cmd("a").Do(func(c *Ctx) { order = append(order, "a") })
	grp.Cmd("b").Guard(func(c *Ctx) bool { return false }).Do(func(c *Ctx) { order = append(order, "b") })
	run(b, msgUpdate(1, "/a"))
	run(b, msgUpdate(1, "/b"))
	if got := strings.Join(order, ","); got != "g1,grp,a,g1-end,g1,grp,g1-end" {
		t.Fatalf("order %s", got)
	}
}

func TestPanicRecovered(t *testing.T) {
	_, b := newFake(t)
	var reported atomic.Bool
	b.onError = func(err error, c *Ctx) { reported.Store(true) }
	b.On().Cmd("boom").Do(func(c *Ctx) { panic("x") })
	run(b, msgUpdate(1, "/boom"))
	if !reported.Load() {
		t.Fatal("panic not reported")
	}
}

func TestStateFlowAndSession(t *testing.T) {
	f, b := newFake(t)
	f.results["sendMessage"] = okMsg
	var name string
	b.On().Cmd("reg").Do(func(c *Ctx) { c.SetState("ask_name") })
	b.On().State("ask_name").Do(func(c *Ctx) {
		name = c.Text()
		c.Session().Set("n", 5)
		c.ClearState()
	})
	run(b, msgUpdate(1, "/reg"))
	run(b, msgUpdate(1, "علی"))
	if name != "علی" {
		t.Fatalf("name=%q", name)
	}
	if st, _ := b.store.Load(context.Background(), SessionKey{1, 1}); st == nil || st.Data["n"] != 5 {
		t.Fatalf("session not persisted: %+v", st)
	}
}

func TestOrderedPerChatParallelAcrossChats(t *testing.T) {
	_, b := newFake(t)
	var seq []int
	done := make(chan struct{})
	b.On().Cmd("n").Do(func(c *Ctx) {
		time.Sleep(5 * time.Millisecond)
		seq = append(seq, c.ArgInt(0))
		if len(seq) == 10 {
			close(done)
		}
	})
	for i := 1; i <= 10; i++ {
		u := msgUpdate(1, "/n "+string(rune('0'+i%10)))
		u.UpdateID = int64(i)
		b.Push(u)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout")
	}
	for i, v := range seq {
		if v != (i+1)%10 {
			t.Fatalf("order broken: %v", seq)
		}
	}
}

func TestCooldown(t *testing.T) {
	_, b := newFake(t)
	n := 0
	b.On().Cmd("c").Cooldown(time.Hour, "").Do(func(c *Ctx) { n++ })
	run(b, msgUpdate(1, "/c"))
	run(b, msgUpdate(1, "/c"))
	run(b, msgUpdate(2, "/c"))
	if n != 2 {
		t.Fatalf("n=%d", n)
	}
}

func TestEditNotModifiedIsIgnored(t *testing.T) {
	f, b := newFake(t)
	f.results["editMessageText"] = `{"ok":false,"error_code":400,"description":"Bad Request: message is not modified"}`
	if _, err := b.Edit(1, 5).Text("x").Go(); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyCallbackAnswerFallsBackToMessage(t *testing.T) {
	f, b := newFake(t)
	f.results["sendMessage"] = okMsg
	c := b.newCtx(&Update{CallbackQuery: &CallbackQuery{ID: "1abc", Message: &Message{Chat: Chat{ID: 3}}}})
	if err := c.Answer().Text("hi").Go(); err != nil {
		t.Fatal(err)
	}
	if f.count("sendMessage") != 1 || f.count("answerCallbackQuery") != 0 {
		t.Fatal("legacy fallback failed")
	}
}

func TestPayInvoiceValidationAndCall(t *testing.T) {
	f, b := newFake(t)
	f.results["sendInvoice"] = okMsg
	if _, err := b.Pay(1).Invoice("t", "d", "p", TestWalletToken).Go(); err == nil {
		t.Fatal("expected price error")
	}
	if _, err := b.Pay(1).Invoice("t", "d", "p", TestWalletToken).Price("کالا", 50000).Photo("https://x/i.png").Go(); err != nil {
		t.Fatal(err)
	}
	body := f.last("sendInvoice").Body
	if body["provider_token"] != TestWalletToken || body["photo_url"] == nil {
		t.Fatalf("%v", body)
	}
}

func TestPreCheckoutAnswer(t *testing.T) {
	f, b := newFake(t)
	b.On().PreCheckout().Do(func(c *Ctx) { _, _ = c.PreCheckout().Reject("no").Go() })
	run(b, &Update{PreCheckoutQuery: &PreCheckoutQuery{ID: "q1", From: User{ID: 1}}})
	body := f.last("answerPreCheckoutQuery").Body
	if body["ok"] != false || body["error_message"] != "no" || body["pre_checkout_query_id"] != "q1" {
		t.Fatalf("%v", body)
	}
}

func TestBusinessRestrictions(t *testing.T) {
	f, b := newFake(t)
	f.results["sendMessage"] = okMsg
	if _, err := b.Business().Send(1).Text("x").Go(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.srv.URL, "127") || f.last("sendMessage") == nil {
		t.Fatal("no call")
	}
	if _, err := b.Business().Send("@chan").Text("x").Go(); !errors.Is(err, ErrBusinessUnsupported) {
		t.Fatalf("got %v", err)
	}
	if _, err := b.Business().Send(1).Photo(FileBytes("x.png", []byte("x"))).Go(); !errors.Is(err, ErrBusinessUnsupported) {
		t.Fatalf("got %v", err)
	}
}

func TestMiniAppVerify(t *testing.T) {
	_, b := newFake(t)
	user, _ := json.Marshal(WebAppUser{ID: 5, FirstName: "Ali"})
	vals := url.Values{"auth_date": {itoa(time.Now().Unix())}, "query_id": {"q"}, "user": {string(user)}}
	sign := func(v url.Values) string {
		keys := []string{"auth_date", "query_id", "user"}
		var lines []string
		for _, k := range keys {
			lines = append(lines, k+"="+v.Get(k))
		}
		s := hmac.New(sha256.New, []byte("WebAppData"))
		s.Write([]byte(testToken))
		m := hmac.New(sha256.New, s.Sum(nil))
		m.Write([]byte(strings.Join(lines, "\n")))
		return hex.EncodeToString(m.Sum(nil))
	}
	vals.Set("hash", sign(vals))
	d, err := b.MiniApp().Verify(vals.Encode()).Go()
	if err != nil || d.User.ID != 5 {
		t.Fatalf("%v %+v", err, d)
	}
	vals.Set("query_id", "tampered")
	if _, err := b.MiniApp().Verify(vals.Encode()).Go(); !errors.Is(err, ErrBadInitData) {
		t.Fatalf("got %v", err)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestSafirSendAndErrors(t *testing.T) {
	f, _ := newFake(t)
	f.results["send_message"] = `{"message_id":"m1","error_data":null}`
	s := NewSafir("key", 99).BaseURL(f.srv.URL)
	r, err := s.To("0912 345 6789").Text("hi").Secure().Link("site", "https://bale.ai").Go()
	if err != nil || r.MessageID != "m1" {
		t.Fatalf("%v %+v", err, r)
	}
	b := f.last("send_message").Body
	if b["phone_number"] != "989123456789" || b["bot_id"].(float64) != 99 || b["request_id"] == "" {
		t.Fatalf("%v", b)
	}
	if !b["message_data"].(map[string]any)["is_secure"].(bool) {
		t.Fatal("secure lost")
	}
	f.results["send_message"] = `{"error_data":[{"phone_number":"989123456789","code":17,"description":"NotBaleUser"}]}`
	_, err = s.To("09123456789").OTP("1234").Go()
	if !IsSafirCode(err, SafirNotBaleUser) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.To("123").Text("x").Go(); !errors.Is(err, ErrInvalidPhone) {
		t.Fatalf("got %v", err)
	}
}

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"09123456789": "989123456789", "+989123456789": "989123456789",
		"۰۹۱۲۳۴۵۶۷۸۹": "989123456789", "9123456789": "989123456789", "00989123456789": "989123456789",
	} {
		if got, err := NormalizePhone(in); err != nil || got != want {
			t.Fatalf("%s -> %s %v", in, got, err)
		}
	}
}

func TestLinksAndFormat(t *testing.T) {
	if LinkStart("bot", "ref 1") != "https://ble.ir/bot?start=ref+1" {
		t.Fatal(LinkStart("bot", "ref 1"))
	}
	if LinkMiniApp("bot", "o1", "compact") != "https://ble.ir/bot?startapp=o1&mode=compact" {
		t.Fatal(LinkMiniApp("bot", "o1", "compact"))
	}
	if Mention("علی", 5) != "[علی](uid:5)" || Bold("x") != " *x* " {
		t.Fatal("format")
	}
	if LinkShare("https://a.b", "سلام دنیا") != "https://ble.ir/share?text=%D8%B3%D9%84%D8%A7%D9%85%20%D8%AF%D9%86%DB%8C%D8%A7&url=https%3A%2F%2Fa.b" {
		t.Fatal(LinkShare("https://a.b", "سلام دنیا"))
	}
}

func TestCommandsSyncValidation(t *testing.T) {
	f, b := newFake(t)
	if _, err := b.Commands().Add("بد", "x").Go(); err == nil {
		t.Fatal("expected invalid name")
	}
	b.On().Cmd("start").Desc("شروع").Do(func(c *Ctx) {})
	if _, err := b.Commands().FromRoutes().Go(); err != nil {
		t.Fatal(err)
	}
	if f.last("setMyCommands") == nil {
		t.Fatal("not published")
	}
}

func TestFileStoreRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.json")
	fs, err := NewFileStore(p, 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = fs.Save(context.Background(), SessionKey{1, 2}, &SessionData{State: "x", Data: map[string]any{"a": 1}})
	_ = fs.Close()
	fs2, err := NewFileStore(p, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer fs2.Close()
	d, _ := fs2.Load(context.Background(), SessionKey{1, 2})
	if d == nil || d.State != "x" {
		t.Fatalf("%+v", d)
	}
}

func TestPollingEndToEnd(t *testing.T) {
	f, b := newFake(t)
	f.results["getMe"] = `{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"B","username":"b_bot"}}`
	f.results["getUpdates"] = `{"ok":true,"result":[{"update_id":5,"message":{"message_id":1,"text":"/ping","date":1,"chat":{"id":9,"type":"private"},"from":{"id":9,"first_name":"x"}}}]}`
	f.results["sendMessage"] = okMsg
	ctx, cancel := context.WithCancel(context.Background())
	b.On().Cmd("ping").Do(func(c *Ctx) { _, _ = c.ReplyText("pong"); cancel() })
	done := make(chan error, 1)
	go func() { done <- b.Run().Context(ctx).Polling().Timeout(0).Go() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout")
	}
	if f.last("sendMessage").Body["text"] != "pong" {
		t.Fatal("no reply")
	}
}

func TestSayShowAndToast(t *testing.T) {
	f, b := newFake(t)
	f.results["sendMessage"] = okMsg
	f.results["editMessageText"] = okMsg
	home := func(c *Ctx) { _, _ = c.Show("خانه", Row{"الف", "a"}, Row{"ب", "b", "ج", "c"}) }
	b.On().Cmd("home").Do(home)
	b.On().Callback("home").Do(home)
	b.On().Cmd("say").Do(func(c *Ctx) { _, _ = c.Say("سلام", "x", "y") })
	b.On().Callback("t").Do(func(c *Ctx) { _ = c.Toast("ok") })

	run(b, msgUpdate(1, "/home"))
	if f.count("sendMessage") != 1 {
		t.Fatal("Show on a command must send")
	}
	rows := f.last("sendMessage").Body["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
	if len(rows) != 2 || len(rows[1].([]any)) != 2 {
		t.Fatalf("rows %v", rows)
	}
	cb := func(d string) *Update {
		return &Update{CallbackQuery: &CallbackQuery{ID: "2z", Data: d, Message: &Message{MessageID: 4, Text: "old", Chat: Chat{ID: 1}}}}
	}
	run(b, cb("home"))
	if f.count("editMessageText") != 1 {
		t.Fatal("Show on a button must edit")
	}
	run(b, msgUpdate(1, "/say"))
	run(b, cb("t"))
	if f.last("answerCallbackQuery").Body["text"] != "ok" || f.count("answerCallbackQuery") != 2 {
		t.Fatalf("toast: %v", f.last("answerCallbackQuery").Body)
	}
}

func TestDuplicateMsgRouteWarns(t *testing.T) {
	var buf bytes.Buffer
	f, _ := newFake(t)
	b := New(testToken).BaseURL(f.srv.URL).Logger(slog.New(slog.NewTextHandler(&buf, nil))).MustGo()
	b.On().Msg().Do(func(c *Ctx) {})
	b.On().Msg().Do(func(c *Ctx) {})
	if !strings.Contains(buf.String(), "registered twice") || !strings.Contains(buf.String(), "Msg()") {
		t.Fatalf("no warning:\n%s", buf.String())
	}
}
