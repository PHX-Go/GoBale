package gobale

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Upload limits documented by Bale for multipart uploads
const (
	MaxPhotoUpload int64 = 10 << 20
	MaxFileUpload  int64 = 50 << 20
)

type fileKind uint8

const (
	fileID fileKind = iota
	fileURL
	fileUpload
)

// InputFile describes media to send: an existing file_id, a URL or a new upload
type InputFile struct {
	kind  fileKind
	value string
	name  string
	size  int64
	open  func() (io.ReadCloser, error)
}

// FileID references a file already stored on Bale servers (recommended)
func FileID(id string) InputFile { return InputFile{kind: fileID, value: id} }

// FileURL lets Bale download the file from the internet
func FileURL(u string) InputFile { return InputFile{kind: fileURL, value: u} }

// FilePath uploads a local file
func FilePath(path string) InputFile {
	f := InputFile{kind: fileUpload, value: path, name: filepath.Base(path)}
	if st, err := os.Stat(path); err == nil {
		f.size = st.Size()
	} else {
		f.size = -1
	}
	f.open = func() (io.ReadCloser, error) { return os.Open(path) }
	return f
}

// FileBytes uploads in-memory data
func FileBytes(name string, data []byte) InputFile {
	return InputFile{kind: fileUpload, name: name, size: int64(len(data)), open: func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data)), nil
	}}
}

// FileReader uploads data from a reader (single use, cannot be retried)
func FileReader(name string, r io.Reader) InputFile {
	return InputFile{kind: fileUpload, name: name, size: -1, open: func() (io.ReadCloser, error) {
		if rc, ok := r.(io.ReadCloser); ok {
			return rc, nil
		}
		return io.NopCloser(r), nil
	}}
}

// IsUpload reports whether the file will be sent as multipart
func (f InputFile) IsUpload() bool { return f.kind == fileUpload }

// toInputFile normalizes strings and InputFile values; strings are auto-detected
func toInputFile(v any) (InputFile, error) {
	switch t := v.(type) {
	case InputFile:
		return t, nil
	case *InputFile:
		if t != nil {
			return *t, nil
		}
	case string:
		switch {
		case strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://"):
			return FileURL(t), nil
		case isLocalFile(t):
			return FilePath(t), nil
		case t != "":
			return FileID(t), nil
		}
	case []byte:
		return FileBytes("file", t), nil
	}
	return InputFile{}, fmt.Errorf("gobale: unsupported file value %T", v)
}

func isLocalFile(p string) bool {
	if len(p) > 4096 || strings.ContainsAny(p, "\n\r") {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// param converts the file into a request parameter value
func (f InputFile) param() any {
	if f.kind == fileUpload {
		return f
	}
	return f.value
}

// checkSize validates the multipart upload limit
func (f InputFile) checkSize(limit int64) error {
	if f.kind != fileUpload || f.size < 0 {
		return nil
	}
	if f.size > limit {
		return fmt.Errorf("%w: %d bytes > %d bytes", ErrFileTooLarge, f.size, limit)
	}
	return nil
}
