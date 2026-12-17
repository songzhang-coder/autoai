package session

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"autoai/agent/internal/access"
	"autoai/agent/internal/common/httpx"
)

const (
	blobMaxBytes = 512 << 20
	blobTTL      = 30 * time.Minute
	blobIDBytes  = 16
)

var (
	errBlobNotFound = errors.New("文件不存在或已过期")
	errBlobTooLarge = errors.New("文件超过 512MB")
)

type blobMeta struct {
	id        string
	sessionID string
	userID    string
	name      string
	bytes     int64
	path      string
	expire    time.Time
}

type blobStore struct {
	dir   string
	mu    sync.Mutex
	items map[string]*blobMeta
}

func newBlobStore(dir string) *blobStore {
	if strings.TrimSpace(dir) == "" {
		dir = filepath.Join(os.TempDir(), "autoai-session-blobs")
	}
	_ = os.MkdirAll(dir, 0o700)
	return &blobStore{dir: dir, items: map[string]*blobMeta{}}
}

func (s *blobStore) put(sessionID, userID, name string, r io.Reader) (*blobMeta, error) {
	s.sweep()
	id, err := newBlobID()
	if err != nil {
		return nil, err
	}
	name = blobFileName(name)
	dest := filepath.Join(s.dir, id)
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	n, copyErr := io.Copy(f, r)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(dest)
		return nil, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dest)
		return nil, closeErr
	}
	item := &blobMeta{
		id:        id,
		sessionID: sessionID,
		userID:    userID,
		name:      name,
		bytes:     n,
		path:      dest,
		expire:    time.Now().Add(blobTTL),
	}
	s.mu.Lock()
	s.items[id] = item
	s.mu.Unlock()
	return item, nil
}

func (s *blobStore) take(id, sessionID, userID string) (*blobMeta, error) {
	s.sweep()
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.items[id]
	if item == nil || item.sessionID != sessionID || item.userID != userID || time.Now().After(item.expire) {
		return nil, errBlobNotFound
	}
	delete(s.items, id)
	return item, nil
}

func (s *blobStore) sweep() {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, item := range s.items {
		if now.After(item.expire) {
			delete(s.items, id)
			_ = os.Remove(item.path)
		}
	}
}

func newBlobID() (string, error) {
	raw := make([]byte, blobIDBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func blobFileName(name string) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	if name == "" || name == "." || name == ".." {
		return "upload.bin"
	}
	return name
}

func blobOverLimit(contentLength, partSize int64) bool {
	return contentLength > blobMaxBytes+1<<20 || partSize > blobMaxBytes
}

func isBlobID(id string) bool {
	if len(id) != blobIDBytes*2 {
		return false
	}
	for _, c := range id {
		if !unicode.Is(unicode.ASCII_Hex_Digit, c) {
			return false
		}
	}
	return true
}

func (s *blobStore) removeFile(item *blobMeta) {
	if item != nil && item.path != "" {
		_ = os.Remove(item.path)
	}
}

// handleBlobs POST /api/session/blobs?sessionId=：浏览器把文件交到网关磁盘，返回 id。
func (m *Module) handleBlobs(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodPost) {
		return
	}
	scope, ok := access.RequireSession(m.ctx, w, r, access.RequestSessionID(r), access.Web)
	if !ok {
		return
	}
	if blobOverLimit(r.ContentLength, 0) {
		httpx.Error(w, http.StatusRequestEntityTooLarge, errBlobTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, blobMaxBytes+1<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpx.Error(w, http.StatusRequestEntityTooLarge, errBlobTooLarge)
			return
		}
		httpx.Error(w, http.StatusBadRequest, err)
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, errors.New("file 必填"))
		return
	}
	defer file.Close()
	if blobOverLimit(0, hdr.Size) {
		httpx.Error(w, http.StatusRequestEntityTooLarge, errBlobTooLarge)
		return
	}
	name := blobFileName(hdr.Filename)
	if extra := strings.TrimSpace(r.FormValue("name")); extra != "" {
		name = blobFileName(extra)
	}
	item, err := m.blobs.put(scope.SessionID, scope.UserID, name, file)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, err)
		return
	}
	httpx.Created(w, map[string]any{"id": item.id, "bytes": item.bytes, "name": item.name})
}

// handleBlobItem GET /api/session/blobs/{id}?sessionId=：工作环境拉取文件，读完即删。
func (m *Module) handleBlobItem(w http.ResponseWriter, r *http.Request) {
	if !httpx.Method(w, r, http.MethodGet) {
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/session/blobs/"), "/")
	if !isBlobID(id) {
		httpx.Error(w, http.StatusNotFound, errBlobNotFound)
		return
	}
	scope, ok := access.RequireSession(m.ctx, w, r, access.RequestSessionID(r), access.Web, access.Runner)
	if !ok {
		return
	}
	item, err := m.blobs.take(id, scope.SessionID, scope.UserID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, err)
		return
	}
	defer m.blobs.removeFile(item)
	f, err := os.Open(item.path)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, errBlobNotFound)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(item.bytes, 10))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": item.name}))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}
