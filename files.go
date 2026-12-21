package gobale

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// MaxDownload is the largest file bots may download through getFile
const MaxDownload int64 = 20 << 20

// FileChain resolves and downloads a Bale file
type FileChain struct {
	b    *Bot
	ctx  context.Context
	id   string
	file *File
}

// File opens a file chain for a file_id
func (b *Bot) File(fileID string) *FileChain { return &FileChain{b: b, ctx: b.workCtx, id: fileID} }

// File opens a file chain bound to the update context
func (c *Ctx) File(fileID string) *FileChain {
	f := c.Bot.File(fileID)
	f.ctx = c.ctx
	return f
}

// Info calls getFile
func (f *FileChain) Info() (*File, error) {
	if f.file != nil {
		return f.file, nil
	}
	fi, err := newCall[*File](f.b, "getFile").Context(f.ctx).Param("file_id", f.id).Go()
	if err != nil {
		return nil, err
	}
	f.file = fi
	return fi, nil
}

// URL returns the temporary download link (valid for about one hour)
func (f *FileChain) URL() (string, error) {
	fi, err := f.Info()
	if err != nil {
		return "", err
	}
	if fi.FilePath == "" {
		return "", fmt.Errorf("gobale: file %s has no download path", f.id)
	}
	return f.b.tr.fileURL(fi.FilePath), nil
}

// Reader opens the file content for streaming
func (f *FileChain) Reader() (io.ReadCloser, error) {
	u, err := f.URL()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(f.ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, f.b.tr.scrub(err)
	}
	resp, err := f.b.tr.hc.Do(req)
	if err != nil {
		return nil, f.b.tr.scrub(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("gobale: download failed with status %d", resp.StatusCode)
	}
	return resp.Body, nil
}

// Save downloads the file into path (a directory keeps the remote name) and returns the final path
func (f *FileChain) Save(path string) (string, error) {
	rc, err := f.Reader()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		fi, _ := f.Info()
		path = filepath.Join(path, filepath.Base(fi.FilePath))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmp := path + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		os.Remove(tmp)
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	return path, os.Rename(tmp, path)
}
