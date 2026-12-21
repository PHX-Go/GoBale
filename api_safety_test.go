package gobale

import (
	"errors"
	"strings"
	"testing"
)

func TestEmptyAndMalformedTokenMessages(t *testing.T) {
	_, err := New("").Go()
	if !errors.Is(err, ErrInvalidToken) || !strings.Contains(err.Error(), ".env") {
		t.Fatalf("empty token hint missing: %v", err)
	}
	_, err = New("12 34:abc").Go()
	if !errors.Is(err, ErrInvalidToken) || strings.Contains(err.Error(), "12 34") {
		t.Fatalf("token must not be echoed: %v", err)
	}
}

func TestConflictingContentIsAnError(t *testing.T) {
	_, b := newFake(t)
	_, err := b.Send(1).Text("x").Photo("id").Go()
	if !errors.Is(err, ErrConflictingContent) || !strings.Contains(err.Error(), "Photo() called after Text()") {
		t.Fatalf("got %v", err)
	}
	// repeating the same kind is allowed and the last value wins
	f, b2 := newFake(t)
	f.results["sendMessage"] = okMsg
	if _, err := b2.Send(1).Text("a").Text("b").Go(); err != nil || f.last("sendMessage").Body["text"] != "b" {
		t.Fatalf("same kind: %v", err)
	}
}

func TestCaptionRules(t *testing.T) {
	_, b := newFake(t)
	if _, err := b.Send(1).Text("x").Caption("c").Go(); !errors.Is(err, ErrCaptionNeedsMedia) {
		t.Fatalf("got %v", err)
	}
	if _, err := b.Send(1).Photo("id").Caption(strings.Repeat("ا", 4097)).Go(); !errors.Is(err, ErrCaptionTooLong) {
		t.Fatalf("got %v", err)
	}
}

func TestOnlyOneKeyboard(t *testing.T) {
	_, b := newFake(t)
	_, err := b.Send(1).Text("x").Buttons("a", "a").ReplyMenu("b").Go()
	if !errors.Is(err, ErrConflictingKeyboards) {
		t.Fatalf("got %v", err)
	}
	_, err = b.Send(1).Text("x").Buttons("a", "a").RemoveMenu().Go()
	if !errors.Is(err, ErrConflictingKeyboards) {
		t.Fatalf("got %v", err)
	}
}

func TestButtonValidationMessages(t *testing.T) {
	_, b := newFake(t)
	cases := map[string]*SendChain{
		"no action":    b.Send(1).Text("x").Buttons(Btn("سلام")),
		"two actions":  b.Send(1).Text("x").Buttons(Btn("a").Data("d").URL("https://x.y")),
		"empty label":  b.Send(1).Text("x").Buttons(Btn("").Data("d")),
		"http web app": b.Send(1).Text("x").Buttons(Btn("a").WebApp("http://x.y")),
		"empty reply":  b.Send(1).Text("x").ReplyMenu(""),
		"empty pair":   b.Send(1).Text("x").Buttons("a", ""),
	}
	for name, s := range cases {
		if _, err := s.Go(); !errors.Is(err, ErrInvalidButton) {
			t.Fatalf("%s: got %v", name, err)
		}
	}
	// a disabled button needs no action, and a single action is fine
	f, b2 := newFake(t)
	f.results["sendMessage"] = okMsg
	if _, err := b2.Send(1).Text("x").Buttons(Btn("پر است").Disabled(), Btn("ok").Data("ok")).Go(); err != nil {
		t.Fatal(err)
	}
}

func TestLocationAndContactValidation(t *testing.T) {
	_, b := newFake(t)
	if _, err := b.Send(1).Location(91, 0).Go(); !errors.Is(err, ErrInvalidLocation) {
		t.Fatalf("got %v", err)
	}
	if _, err := b.Send(1).Location(10, 10).Accuracy(2000).Go(); !errors.Is(err, ErrInvalidLocation) {
		t.Fatalf("got %v", err)
	}
	if _, err := b.Send(1).Contact("", "x", "").Go(); !errors.Is(err, ErrInvalidContact) {
		t.Fatalf("got %v", err)
	}
}

func TestEditConflicts(t *testing.T) {
	_, b := newFake(t)
	if _, err := b.Edit(1, 2).Text("a").Caption("b").Go(); !errors.Is(err, ErrConflictingContent) {
		t.Fatalf("got %v", err)
	}
	if _, err := b.Edit(1, 2).Buttons("a", "a").ClearButtons().Go(); !errors.Is(err, ErrConflictingKeyboards) {
		t.Fatalf("got %v", err)
	}
}

func TestAnswerTextTruncatedTo200(t *testing.T) {
	f, b := newFake(t)
	c := b.newCtx(&Update{CallbackQuery: &CallbackQuery{ID: "2a", Message: &Message{Chat: Chat{ID: 1}}}})
	if err := c.Answer().Text(strings.Repeat("ب", 500)).Go(); err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(f.last("answerCallbackQuery").Body["text"].(string))); n != 200 {
		t.Fatalf("len %d", n)
	}
}

func TestRouteMisusePanicsAtRegistration(t *testing.T) {
	_, b := newFake(t)
	mustPanic := func(name string, fn func()) {
		defer func() {
			if recover() == nil {
				t.Fatalf("%s must panic", name)
			}
		}()
		fn()
	}
	mustPanic("Do()", func() { b.On().Cmd("x").Do() })
	mustPanic("Cmd()", func() { b.On().Cmd() })
}
