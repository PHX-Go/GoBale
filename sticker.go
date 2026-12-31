package gobale

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"
)

// InputSticker describes a sticker to put in a set. The Bale documentation names this object without
// listing its fields, so they follow the Telegram Bot API that Bale is modelled on.
type InputSticker struct {
	Sticker   any      `json:"sticker"` // file_id, URL or InputFile upload
	Format    string   `json:"format,omitempty"`
	EmojiList []string `json:"emoji_list,omitempty"`
}

// StickersChain manages the sticker sets owned by one user
type StickersChain struct {
	b    *Bot
	ctx  context.Context
	user int64
}

// Stickers opens the sticker set chain for the owner user id
func (b *Bot) Stickers(userID int64) *StickersChain {
	return &StickersChain{b: b, ctx: b.workCtx, user: userID}
}

// Context sets the request context
func (s *StickersChain) Context(ctx context.Context) *StickersChain {
	if ctx != nil {
		s.ctx = ctx
	}
	return s
}

// Upload calls uploadStickerFile with a .WEBP, .PNG, .TGS or .WEBM upload
func (s *StickersChain) Upload(file InputFile) *Call[*File] {
	if !file.IsUpload() {
		return failCall[*File](s.b, errors.New("gobale: uploadStickerFile needs FilePath, FileBytes or FileReader"))
	}
	if err := file.checkSize(MaxFileUpload); err != nil {
		return failCall[*File](s.b, err)
	}
	return newCall[*File](s.b, "uploadStickerFile").Context(s.ctx).Param("user_id", s.user).Param("sticker", file)
}

// prepare resolves one sticker, returning the upload to attach under name (nil when not needed)
func prepareSticker(in InputSticker, name string) (InputSticker, *InputFile, error) {
	f, err := toInputFile(in.Sticker)
	if err != nil {
		return in, nil, err
	}
	if !f.IsUpload() {
		in.Sticker = f.value
		return in, nil, nil
	}
	if err := f.checkSize(MaxFileUpload); err != nil {
		return in, nil, err
	}
	in.Sticker = "attach://" + name
	return in, &f, nil
}

// CreateSet calls createNewStickerSet with 1 to 50 stickers
func (s *StickersChain) CreateSet(name, title string, stickers ...InputSticker) *Call[bool] {
	if name == "" || utf8.RuneCountInString(name) > 64 || title == "" || utf8.RuneCountInString(title) > 64 {
		return failCall[bool](s.b, errors.New("gobale: sticker set name and title must be 1-64 characters"))
	}
	if len(stickers) < 1 || len(stickers) > 50 {
		return failCall[bool](s.b, errors.New("gobale: a new sticker set needs 1 to 50 stickers"))
	}
	c := newCall[bool](s.b, "createNewStickerSet").Context(s.ctx).
		Param("user_id", s.user).Param("name", name).Param("title", title)
	list := make([]InputSticker, len(stickers))
	for i, st := range stickers {
		key := fmt.Sprintf("sticker%d", i)
		out, up, err := prepareSticker(st, key)
		if err != nil {
			return failCall[bool](s.b, err)
		}
		if up != nil {
			c.Param(key, *up)
		}
		list[i] = out
	}
	// the API names this array "sticker"
	return c.Param("sticker", list)
}

// AddToSet calls addStickerToSet
func (s *StickersChain) AddToSet(name string, sticker InputSticker) *Call[bool] {
	if name == "" {
		return failCall[bool](s.b, errors.New("gobale: sticker set name is empty"))
	}
	out, up, err := prepareSticker(sticker, "sticker0")
	if err != nil {
		return failCall[bool](s.b, err)
	}
	c := newCall[bool](s.b, "addStickerToSet").Context(s.ctx).Param("user_id", s.user).Param("name", name)
	if up != nil {
		c.Param("sticker0", *up)
	}
	return c.Param("sticker", out)
}
