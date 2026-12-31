package gobale

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSendSticker(t *testing.T) {
	f, b := newFake(t)
	f.results["sendSticker"] = okMsg
	if _, err := b.Send(1).Sticker("CAACAgIAAxkB").Go(); err != nil {
		t.Fatal(err)
	}
	if f.last("sendSticker").Body["sticker"] != "CAACAgIAAxkB" || f.last("sendSticker").Body["chat_id"].(float64) != 1 {
		t.Fatalf("%v", f.last("sendSticker").Body)
	}
	// an animated sticker is uploaded as multipart
	p := filepath.Join(t.TempDir(), "cat.tgs")
	_ = os.WriteFile(p, []byte("TGSDATA"), 0o600)
	if _, err := b.Send(1).Sticker(FilePath(p)).Go(); err != nil {
		t.Fatal(err)
	}
	c := f.last("sendSticker")
	if !strings.HasPrefix(c.Ctype, "multipart/form-data") || !strings.Contains(c.Raw, "TGSDATA") || !strings.Contains(c.Raw, `filename="cat.tgs"`) {
		t.Fatalf("not a tgs upload: %s", c.Ctype)
	}
	if _, err := b.Send(1).Sticker("id").Caption("x").Go(); !errors.Is(err, ErrCaptionNeedsMedia) {
		t.Fatalf("stickers have no caption: %v", err)
	}
	if _, err := b.Send(1).Text("a").Sticker("id").Go(); !errors.Is(err, ErrConflictingContent) {
		t.Fatalf("%v", err)
	}
	if _, err := b.Business().Send(1).Sticker("id").Go(); !errors.Is(err, ErrBusinessUnsupported) {
		t.Fatalf("business API has no sendSticker: %v", err)
	}
}

func TestGetMeReportsCanJoinGroups(t *testing.T) {
	f, b := newFake(t)
	f.results["getMe"] = `{"ok":true,"result":{"id":1,"is_bot":true,"first_name":"B","username":"b","can_join_groups":true,"has_topics_enabled":true}}`
	u, err := b.Me().Go()
	if err != nil || !u.CanJoinGroups || !u.HasTopicsEnabled {
		t.Fatalf("%+v %v", u, err)
	}
}

func TestProfileTextsAndValidation(t *testing.T) {
	f, b := newFake(t)
	p := b.Profile()
	if ok, err := p.Name("بات من").Go(); err != nil || !ok || f.last("setMyName").Body["name"] != "بات من" {
		t.Fatalf("%v %v", ok, err)
	}
	if _, err := p.Description("خوش آمدید").Go(); err != nil || f.last("setMyDescription").Body["description"] != "خوش آمدید" {
		t.Fatal(err)
	}
	if _, err := p.Description("").Go(); err != nil || f.last("setMyDescription").Body["description"] != "" {
		t.Fatalf("an empty description removes it and must still be sent: %v", err)
	}
	if _, err := p.ShortDescription("کوتاه").Go(); err != nil || f.last("setMyShortDescription").Body["short_description"] != "کوتاه" {
		t.Fatal(err)
	}
	before := len(f.calls)
	for name, c := range map[string]*Call[bool]{
		"empty name":      p.Name(""),
		"long name":       p.Name(strings.Repeat("ا", 65)),
		"long desc":       p.Description(strings.Repeat("ا", 513)),
		"long short desc": p.ShortDescription(strings.Repeat("ا", 256)),
	} {
		if _, err := c.Go(); err == nil {
			t.Fatalf("%s must fail", name)
		}
	}
	if len(f.calls) != before {
		t.Fatal("validation errors must not reach the network")
	}
	f.results["getMyName"] = `{"ok":true,"result":{"name":"بات من"}}`
	f.results["getMyDescription"] = `{"ok":true,"result":{"description":"سلام"}}`
	f.results["getMyShortDescription"] = `{"ok":true,"result":{"short_description":"ک"}}`
	n, _ := p.GetName().Go()
	d, _ := p.GetDescription().Go()
	sd, _ := p.GetShortDescription().Go()
	if n.Name != "بات من" || d.Description != "سلام" || sd.ShortDescription != "ک" {
		t.Fatalf("%+v %+v %+v", n, d, sd)
	}
}

func TestProfileSettings(t *testing.T) {
	f, b := newFake(t)
	if ok, err := b.Profile().Settings().CanJoinGroups(false).Topics(true).Go(); err != nil || !ok {
		t.Fatal(err)
	}
	body := f.last("setMySettings").Body
	if body["can_join_groups"] != false || body["has_topics_enabled"] != true {
		t.Fatalf("%v", body)
	}
	if _, has := body["allows_users_to_create_topics"]; has {
		t.Fatal("options that were not set must not be sent")
	}
	if _, err := b.Profile().Settings().Go(); err == nil {
		t.Fatal("no options")
	}
}

func TestProfilePhoto(t *testing.T) {
	f, b := newFake(t)
	if _, err := b.Profile().Photo("existing_file_id").Go(); err == nil || !strings.Contains(err.Error(), "uploaded") {
		t.Fatalf("file_id: %v", err)
	}
	if _, err := b.Profile().Photo("https://x.y/a.png").Go(); err == nil {
		t.Fatal("url")
	}
	if _, err := b.Profile().Photo(FileBytes("a.png", make([]byte, MaxPhotoUpload+1))).Go(); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("%v", err)
	}
	if len(f.calls) != 0 {
		t.Fatal("rejected photos must not reach the network")
	}
	if ok, err := b.Profile().Photo(FileBytes("avatar.png", []byte("PNGDATA"))).Go(); err != nil || !ok {
		t.Fatal(err)
	}
	c := f.last("setMyProfilePhoto")
	if !strings.HasPrefix(c.Ctype, "multipart/form-data") || !strings.Contains(c.Raw, "PNGDATA") ||
		!strings.Contains(c.Raw, `"photo":"attach://avatar"`) || !strings.Contains(c.Raw, `"type":"static"`) || !strings.Contains(c.Raw, `name="avatar"`) {
		t.Fatalf("multipart body:\n%s", c.Raw)
	}
	if _, err := b.Profile().RemovePhoto().Go(); err != nil || f.last("removeMyProfilePhoto") == nil {
		t.Fatal(err)
	}
}
