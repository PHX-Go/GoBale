package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSmokeMissingToken(t *testing.T) {
	t.Setenv("BOT_TOKEN", "")
	var out, errb bytes.Buffer
	code := run([]string{"-token", ""}, &out, &errb)
	if code != 2 || !strings.Contains(errb.String(), "BOT_TOKEN") {
		t.Fatalf("code=%d err=%q", code, errb.String())
	}
}

func TestSmokeFullRunAgainstFakeServers(t *testing.T) {
	t.Setenv("BOT_TOKEN", "")
	t.Setenv("SMOKE_CHAT_ID", "")
	t.Setenv("OWNER_ID", "")

	baleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		parts := strings.Split(r.URL.Path, "/")
		switch parts[len(parts)-1] {
		case "getMe":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"Smoke","username":"smoke_bot","can_join_groups":true}}`))
		case "getWebhookInfo":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"url":""}}`))
		case "getMyName":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"name":"Smoke Bot"}}`))
		case "getMyDescription":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"description":"hi"}}`))
		case "getMyShortDescription":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"short_description":"short"}}`))
		case "sendMessage", "editMessageText", "sendPhoto":
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":77,"date":1,"chat":{"id":5,"type":"private"}}}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
		}
	}))
	defer baleSrv.Close()

	safirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message_id":"sf-1","error_data":null}`))
	}))
	defer safirSrv.Close()

	var out, errb bytes.Buffer
	code := run([]string{
		"-token", "123456:SMOKETOKEN",
		"-chat", "5",
		"-base", baleSrv.URL,
		"-safir-key", "key",
		"-safir-bot", "99",
		"-phone", "09123456789",
		"-safir-base", safirSrv.URL,
	}, &out, &errb)
	if code != 0 {
		t.Fatalf("code=%d out=%s err=%s", code, out.String(), errb.String())
	}
	for _, want := range []string{
		"[PASS] getMe",
		"[PASS] getWebhookInfo",
		"[PASS] profile.read",
		"[PASS] miniapp.verify",
		"[PASS] send/edit/delete",
		"[PASS] photo/action",
		"[PASS] safir.send",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, out.String())
		}
	}
}

func TestSmokeReportsFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
	}))
	defer srv.Close()

	var out, errb bytes.Buffer
	code := run([]string{"-token", "123456:BAD", "-base", srv.URL}, &out, &errb)
	if code != 1 || !strings.Contains(out.String(), "[FAIL] getMe") {
		t.Fatalf("code=%d out=%s err=%s", code, out.String(), errb.String())
	}
}
