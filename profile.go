package gobale

import (
	"errors"
	"fmt"
	"unicode/utf8"
)

// ProfileChain changes how the bot looks and behaves on Bale: name, texts, photo and settings
type ProfileChain struct{ b *Bot }

// Profile opens the bot profile chain (the bot itself, authenticated by its token)
func (b *Bot) Profile() *ProfileChain { return &ProfileChain{b: b} }

func tooLong(what string, s string, limit int) error {
	return fmt.Errorf("gobale: %s must be at most %d characters, got %d", what, limit, utf8.RuneCountInString(s))
}

// Name sets the bot name (1 to 64 characters)
func (p *ProfileChain) Name(name string) *Call[bool] {
	if n := utf8.RuneCountInString(name); n < 1 || n > 64 {
		return failCall[bool](p.b, fmt.Errorf("gobale: bot name must be 1-64 characters, got %d", n))
	}
	return newCall[bool](p.b, "setMyName").Param("name", name)
}

// GetName reads the bot name
func (p *ProfileChain) GetName() *Call[*BotName] { return newCall[*BotName](p.b, "getMyName") }

// Description sets the welcome text shown in an empty chat (up to 512 characters, "" removes it)
func (p *ProfileChain) Description(text string) *Call[bool] {
	if utf8.RuneCountInString(text) > 512 {
		return failCall[bool](p.b, tooLong("description", text, 512))
	}
	return newCall[bool](p.b, "setMyDescription").Param("description", text)
}

// GetDescription reads the welcome text
func (p *ProfileChain) GetDescription() *Call[*BotDescription] {
	return newCall[*BotDescription](p.b, "getMyDescription")
}

// ShortDescription sets the short text of the profile page (up to 255 characters, "" removes it)
func (p *ProfileChain) ShortDescription(text string) *Call[bool] {
	if utf8.RuneCountInString(text) > 255 {
		return failCall[bool](p.b, tooLong("short description", text, 255))
	}
	return newCall[bool](p.b, "setMyShortDescription").Param("short_description", text)
}

// GetShortDescription reads the profile page text
func (p *ProfileChain) GetShortDescription() *Call[*BotShortDescription] {
	return newCall[*BotShortDescription](p.b, "getMyShortDescription")
}

// Photo changes the profile photo. Bale only accepts a new upload here: pass FilePath, FileBytes or FileReader
// (a file_id or URL is rejected before any request is made).
func (p *ProfileChain) Photo(file any) *Call[bool] {
	in, err := toInputFile(file)
	if err != nil {
		return failCall[bool](p.b, err)
	}
	if in.kind != fileUpload {
		return failCall[bool](p.b, errors.New("gobale: the profile photo must be uploaded (FilePath, FileBytes or FileReader); file_id and URLs are not accepted"))
	}
	if err := in.checkSize(MaxPhotoUpload); err != nil {
		return failCall[bool](p.b, err)
	}
	return newCall[bool](p.b, "setMyProfilePhoto").
		Param("photo", map[string]any{"type": "static", "photo": "attach://avatar"}).
		Param("avatar", in)
}

// RemovePhoto deletes the profile photo
func (p *ProfileChain) RemovePhoto() *Call[bool] { return newCall[bool](p.b, "removeMyProfilePhoto") }

// SettingsChain changes bot settings; only the options you set are sent
type SettingsChain struct {
	b      *Bot
	params map[string]any
}

// Settings opens the setMySettings chain
func (p *ProfileChain) Settings() *SettingsChain {
	return &SettingsChain{b: p.b, params: map[string]any{}}
}

// CanJoinGroups allows or forbids adding the bot to groups
func (s *SettingsChain) CanJoinGroups(v bool) *SettingsChain {
	s.params["can_join_groups"] = v
	return s
}

// Topics enables or disables topics in private chats with the bot
func (s *SettingsChain) Topics(v bool) *SettingsChain {
	s.params["has_topics_enabled"] = v
	return s
}

// UserTopics lets users create and delete topics in their private chat
func (s *SettingsChain) UserTopics(v bool) *SettingsChain {
	s.params["allows_users_to_create_topics"] = v
	return s
}

// Go sends the settings; at least one option is required
func (s *SettingsChain) Go() (bool, error) {
	if len(s.params) == 0 {
		return false, errors.New("gobale: Settings() needs at least one option")
	}
	call := newCall[bool](s.b, "setMySettings")
	for k, v := range s.params {
		call.Param(k, v)
	}
	return call.Go()
}
