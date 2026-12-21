package gobale_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gobale "github.com/PHX-Go/GoBale"
	"github.com/PHX-Go/GoBale/gobaletest"
)

func TestLeaveChatHelpers(t *testing.T) {
	tt := gobaletest.New(t)
	tt.Bot.On().Cmd("bye").Do(func(c *gobale.Ctx) {
		if _, err := c.Leave().Go(); err != nil {
			t.Fatal(err)
		}
	})
	tt.User(5).InGroup(-77).Says("/bye")
	if _, err := tt.Bot.Leave(-88).Go(); err != nil {
		t.Fatal(err)
	}
	calls := tt.Calls("leaveChat")
	if len(calls) != 2 || calls[0].Params["chat_id"].(float64) != -77 || calls[1].Params["chat_id"].(float64) != -88 {
		t.Fatalf("unexpected leaveChat calls: %+v", calls)
	}
}

func TestMessageEntitiesUTF16(t *testing.T) {
	// "😀 @ali /start" -> 😀 is 2 UTF-16 units, space=1, @ali starts at 3 len 4, space=1, /start starts at 8 len 6
	m := &gobale.Message{
		Text: "😀 @ali /start",
		Entities: []gobale.MessageEntity{
			{Type: gobale.EntityMention, Offset: 3, Length: 4},
			{Type: gobale.EntityBotCommand, Offset: 8, Length: 6},
		},
	}
	if got := m.Mentions(); len(got) != 1 || got[0] != "@ali" {
		t.Fatalf("mentions: %v", got)
	}
	if got := m.Commands(); len(got) != 1 || got[0] != "/start" {
		t.Fatalf("commands: %v", got)
	}

	capMsg := &gobale.Message{
		Caption: "سلام @bale",
		CaptionEntities: []gobale.MessageEntity{
			{Type: gobale.EntityMention, Offset: 5, Length: 5},
		},
	}
	if got := capMsg.Mentions(); len(got) != 1 || got[0] != "@bale" {
		t.Fatalf("caption mentions: %v", got)
	}
}

func TestDeepLinkUnknownCallbackTopicAndStatePriority(t *testing.T) {
	tt := gobaletest.New(t)
	var got []string

	tt.Bot.On().DeepLink("ref_*").Do(func(c *gobale.Ctx) { got = append(got, "ref:"+c.ParamAt(0)) })
	tt.Bot.On().DeepLink("ord:{id}").Do(func(c *gobale.Ctx) { got = append(got, "ord:"+c.Param("id")) })
	tt.Bot.On().Cmd("start").Do(func(c *gobale.Ctx) { got = append(got, "start:"+c.StartParam()) })
	tt.Bot.On().UnknownCallback().Do(func(c *gobale.Ctx) { _ = c.Alert("دکمه منقضی شده") })
	tt.Bot.On().TopicCreated().Do(func(c *gobale.Ctx) { got = append(got, "topic:"+c.Message.ForumTopicCreated.Name) })
	tt.Bot.On().Cmd("form").Do(func(c *gobale.Ctx) { c.SetState("in_form") })
	tt.Bot.On().State("in_form").Do(func(c *gobale.Ctx) {
		got = append(got, "state:"+c.Text())
		c.ClearState()
	})
	tt.Bot.On().Unknown().Do(func(c *gobale.Ctx) { got = append(got, "unknown:"+c.Cmd()) })
	tt.Bot.On().Msg().Do(func(c *gobale.Ctx) { got = append(got, "msg:"+c.Text()) })

	u := tt.User(1)
	u.Says("/start ref_vip99").
		Says("/start ord:42").
		Says("/start other").
		Says("/start").
		Says("/wat").
		Says("/form").
		Says("/cancel") // inside state, must reach State("in_form") instead of Unknown()

	u.Sends(&gobale.Update{Message: &gobale.Message{
		MessageID: 99, Chat: gobale.Chat{ID: 1, Type: gobale.ChatPrivate}, From: &gobale.User{ID: 1},
		MessageThreadID: 55, ForumTopicCreated: &gobale.ForumTopicCreated{Name: "پشتیبانی"},
	}})
	u.Sends(&gobale.Update{CallbackQuery: &gobale.CallbackQuery{
		ID: "2cb", From: gobale.User{ID: 1}, Data: "legacy:999",
		Message: &gobale.Message{MessageID: 1, Chat: gobale.Chat{ID: 1, Type: gobale.ChatPrivate}},
	}})

	want := "ref:vip99|ord:42|start:other|start:|unknown:wat|state:/cancel|topic:پشتیبانی"
	if strings.Join(got, "|") != want {
		t.Fatalf("\n got %s\nwant %s", strings.Join(got, "|"), want)
	}
	if toasts := tt.Toasts(); len(toasts) != 1 || toasts[0] != "دکمه منقضی شده" {
		t.Fatalf("toasts: %v", toasts)
	}
}

func TestKeepTypingForwardCopyAndCtxGet(t *testing.T) {
	tt := gobaletest.New(t)
	var role string
	var ok bool
	tt.Bot.On().Use(func(c *gobale.Ctx) {
		c.Set("role", "vip")
		c.Next()
	})
	tt.Bot.On().Msg().Do(func(c *gobale.Ctx) {
		role, ok = gobale.CtxGet[string](c, "role")
		c.WithTyping(func() {
			_, _ = c.ForwardTo(99).Go()
			_, _ = c.CopyTo(100).Go()
		})
	})

	tt.User(5).Says("hello")
	if !ok || role != "vip" {
		t.Fatalf("CtxGet: %q %v", role, ok)
	}
	if len(tt.Calls("sendChatAction")) == 0 || len(tt.Calls("forwardMessage")) != 1 || len(tt.Calls("copyMessage")) != 1 {
		t.Fatalf("calls: action=%d fwd=%d copy=%d", len(tt.Calls("sendChatAction")), len(tt.Calls("forwardMessage")), len(tt.Calls("copyMessage")))
	}
}

func TestCallbackDebounceAndCollectMediaGroup(t *testing.T) {
	tt := gobaletest.New(t)
	var clicks []string
	var albumSizes []int
	var singlePhotos int
	var mu sync.Mutex

	tt.Bot.On().Use(
		gobale.CallbackDebounce(time.Hour, "صبر کنید"),
		gobale.CollectMediaGroup(25*time.Millisecond, func(c *gobale.Ctx, msgs []*gobale.Message) {
			mu.Lock()
			albumSizes = append(albumSizes, len(msgs))
			mu.Unlock()
			_, _ = c.ReplyText("album:" + strconv.Itoa(len(msgs)))
		}),
	)
	tt.Bot.On().Cmd("m").Do(func(c *gobale.Ctx) { _, _ = c.Say("choose", "A", "a", "B", "b") })
	tt.Bot.On().Callback("a").Do(func(c *gobale.Ctx) { clicks = append(clicks, "a") })
	tt.Bot.On().Callback("b").Do(func(c *gobale.Ctx) { clicks = append(clicks, "b") })
	tt.Bot.On().Photo().Do(func(c *gobale.Ctx) { singlePhotos++ })

	u := tt.User(1).Says("/m").Presses("a").Presses("a").Presses("b")
	if strings.Join(clicks, ",") != "a,b" {
		t.Fatalf("debounce clicks=%v", clicks)
	}

	for i := range 3 {
		u.Sends(&gobale.Update{Message: &gobale.Message{
			MessageID:    int64(10 + i),
			Chat:         gobale.Chat{ID: 1, Type: gobale.ChatPrivate},
			From:         &gobale.User{ID: 1},
			MediaGroupID: "mg1",
			Photo:        []gobale.PhotoSize{{FileID: "p" + strconv.Itoa(i)}},
		}})
	}
	u.SaysPhoto("single", "") // no MediaGroupID -> hits Photo() directly

	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		mu.Lock()
		done := len(albumSizes) == 1
		mu.Unlock()
		if done {
			break
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(albumSizes) != 1 || albumSizes[0] != 3 || singlePhotos != 1 {
		t.Fatalf("albumSizes=%v singlePhotos=%d", albumSizes, singlePhotos)
	}
	tt.ExpectText(1, "album:3")
}

func TestCollectMediaGroupRunsInChatMailbox(t *testing.T) {
	tt := gobaletest.New(t)
	started := make(chan struct{}, 1)
	done := make(chan struct{}, 1)
	tt.Bot.On().Use(
		gobale.CollectMediaGroup(20*time.Millisecond, func(c *gobale.Ctx, msgs []*gobale.Message) {
			started <- struct{}{}
			c.Session().Set("album_count", len(msgs))
			// sleep briefly to prove the queued /check waits for this mailbox turn
			time.Sleep(30 * time.Millisecond)
			c.Session().Set("album_done", true)
		}),
	)
	var sawDone bool
	var sawCount int
	tt.Bot.On().Cmd("check").Do(func(c *gobale.Ctx) {
		sawCount = c.Session().Int("album_count")
		sawDone = c.Session().Bool("album_done")
		done <- struct{}{}
	})

	for i := range 2 {
		tt.Bot.Push(&gobale.Update{
			UpdateID: int64(i + 1),
			Message: &gobale.Message{
				MessageID:    int64(i + 1),
				Chat:         gobale.Chat{ID: 77, Type: gobale.ChatPrivate},
				From:         &gobale.User{ID: 77, FirstName: "A"},
				MediaGroupID: "alb1",
				Photo:        []gobale.PhotoSize{{FileID: "p" + strconv.Itoa(i)}},
			},
		})
	}

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for album callback to start")
	}
	tt.Bot.Push(&gobale.Update{
		UpdateID: 3,
		Message: &gobale.Message{
			MessageID: 3,
			Chat:      gobale.Chat{ID: 77, Type: gobale.ChatPrivate},
			From:      &gobale.User{ID: 77, FirstName: "A"},
			Text:      "/check",
		},
	})

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for /check")
	}
	if sawCount != 2 || !sawDone {
		t.Fatalf("expected mailbox-ordered session values (2, true), got (%d, %v)", sawCount, sawDone)
	}
}

type ctxObs struct {
	updates atomic.Int32
	apis    atomic.Int32
}

func (o *ctxObs) ObserveUpdate(string, time.Duration, bool)                         { o.updates.Add(100) }
func (o *ctxObs) ObserveAPI(string, time.Duration, error)                           { o.apis.Add(100) }
func (o *ctxObs) ObserveUpdateContext(context.Context, string, time.Duration, bool) { o.updates.Add(1) }
func (o *ctxObs) ObserveAPIContext(context.Context, string, time.Duration, error)   { o.apis.Add(1) }

func TestContextObserverAndOwnerZeroIgnored(t *testing.T) {
	obs := &ctxObs{}
	tt := gobaletest.New(t, func(b *gobale.Builder) {
		b.Owner(0).Observer(obs)
	})
	var ownerHit bool
	tt.Bot.On().Msg().Owner().Do(func(c *gobale.Ctx) { ownerHit = true })
	tt.Bot.On().Cmd("hi").Do(func(c *gobale.Ctx) { _, _ = c.Say("hi") })

	// channel-like update without From (UserID == 0) must never match Owner()
	tt.Bot.Process(&gobale.Update{UpdateID: 1, Message: &gobale.Message{
		MessageID: 1, Text: "anon", Chat: gobale.Chat{ID: -100, Type: gobale.ChatChannel},
	}})
	tt.User(5).Says("/hi")
	if ownerHit {
		t.Fatal("Owner(0) must never grant access to UserID 0")
	}
	if obs.updates.Load() != 2 || obs.apis.Load() != 1 {
		t.Fatalf("expected ContextObserver methods only, got updates=%d apis=%d", obs.updates.Load(), obs.apis.Load())
	}
}

func TestEditLimitsMiniAppChatFieldsAndSafirOTP(t *testing.T) {
	tt := gobaletest.New(t)
	if _, err := tt.Bot.Edit(1, 2).Text(strings.Repeat("a", 4097)).Go(); err == nil {
		t.Fatal("expected edit text limit error")
	}
	if _, err := tt.Bot.Edit(1, 2).Caption(strings.Repeat("a", 4097)).Go(); !errors.Is(err, gobale.ErrCaptionTooLong) {
		t.Fatalf("want ErrCaptionTooLong, got %v", err)
	}
	if len(tt.Calls("editMessageText")) != 0 || len(tt.Calls("editMessageCaption")) != 0 {
		t.Fatal("invalid edits must fail before network")
	}

	vals := url.Values{
		"auth_date":     {strconv.FormatInt(time.Now().Unix(), 10)},
		"query_id":      {"q1"},
		"chat_type":     {"group"},
		"chat_instance": {"ci-99"},
	}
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
	secret.Write([]byte(gobaletest.Token))
	mac := hmac.New(sha256.New, secret.Sum(nil))
	mac.Write([]byte(strings.Join(lines, "\n")))
	vals.Set("hash", hex.EncodeToString(mac.Sum(nil)))

	d, err := tt.Bot.MiniApp().Verify(vals.Encode()).Go()
	if err != nil || d.ChatType != "group" || d.ChatInstance != "ci-99" {
		t.Fatalf("miniapp chat fields: %+v %v", d, err)
	}

	sf := gobaletest.NewSafir(t)
	if _, err := sf.Safir.To("09123456789").OTP("abc").Go(); err == nil {
		t.Fatal("non-numeric OTP must fail")
	}
	if _, err := sf.Safir.To("09123456789").OTP("۱۲۳۴").Go(); err != nil {
		t.Fatal(err)
	}
	if sf.Last().OTP != "1234" {
		t.Fatalf("OTP=%q", sf.Last().OTP)
	}
}

func TestEditTextfCaptionfAndT(t *testing.T) {
	tr := gobale.NewI18n("fa").
		Add("fa", map[string]string{"hi": "سلام {name}"}).
		Add("en", map[string]string{"hi": "Hello {name}"})
	tt := gobaletest.New(t, func(b *gobale.Builder) { b.I18n(tr) })

	tt.Bot.On().Cmd("m").Do(func(c *gobale.Ctx) {
		_, _ = c.Say("old", "tf", "tf", "cf", "cf", "tr", "tr")
	})
	tt.Bot.On().Callback("tf").Do(func(c *gobale.Ctx) {
		if _, err := c.Edit().Textf("شماره %d", 42).Go(); err != nil {
			t.Errorf("Textf: %v", err)
		}
	})
	tt.Bot.On().Callback("cf").Do(func(c *gobale.Ctx) {
		if _, err := c.Edit().Captionf("کپشن %s", "جدید").Go(); err != nil {
			t.Errorf("Captionf: %v", err)
		}
	})
	tt.Bot.On().Callback("tr").Do(func(c *gobale.Ctx) {
		c.SetLang("en")
		if _, err := c.Edit().T("hi", "name", "Ali").Go(); err != nil {
			t.Errorf("T: %v", err)
		}
	})

	u := tt.User(1).Says("/m")
	u.Presses("tf")
	if got := tt.Last(1).Text; got != "شماره 42" {
		t.Fatalf("Textf got %q", got)
	}
	u.Presses("tr")
	if got := tt.Last(1).Text; got != "Hello Ali" {
		t.Fatalf("T got %q", got)
	}
	u.Presses("cf")
	if got := tt.Last(1).Caption; got != "کپشن جدید" {
		t.Fatalf("Captionf got %q", got)
	}
}

func TestDuplicateSliceRoutesWarn(t *testing.T) {
	var buf bytes.Buffer
	tt := gobaletest.New(t, func(b *gobale.Builder) {
		b.Logger(slog.New(slog.NewTextHandler(&buf, nil)))
	})
	noop := func(c *gobale.Ctx) {}

	tt.Bot.On().DeepLink("ref_*").Do(noop)
	tt.Bot.On().DeepLink("ref_*").Do(noop)
	tt.Bot.On().Regex(`^id (\d+)$`).Do(noop)
	tt.Bot.On().Regex(`^id (\d+)$`).Do(noop)
	tt.Bot.On().Callback("item:{id}").Do(noop)
	tt.Bot.On().Callback("item:{id}").Do(noop)

	out := buf.String()
	for _, want := range []string{"earlier one wins", "deep_link", "regex", "callback"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in logs:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "route registered twice"); got != 3 {
		t.Fatalf("expected 3 duplicate warnings, got %d:\n%s", got, out)
	}
}
