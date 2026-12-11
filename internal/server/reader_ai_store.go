package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/yeasy/mdpress/internal/readerai"
	"github.com/yeasy/mdpress/pkg/utils"
)

type readerAIRecord struct {
	HostID        string                                  `json:"hostId,omitempty"`
	ChatGPT       map[string]*readerai.ChatGPTCredentials `json:"chatgpt,omitempty"`
	ActiveAccount string                                  `json:"activeAccount,omitempty"`
	OpenRouter    string                                  `json:"openrouter,omitempty"`
	KeyProvider   string                                  `json:"keyProvider,omitempty"`
	APIKey        string                                  `json:"apiKey,omitempty"`
}

type readerAIProfile struct {
	mu         sync.Mutex
	path       string
	record     readerAIRecord
	loaded     bool
	dirty      bool
	chatCtx    context.Context
	cancelChat context.CancelFunc
	pending    map[string]*readerAILogin
	failed     map[string]*readerAIProblem
}

func (a *ReaderAI) profile(browserID string) *readerAIProfile {
	digest := sha256.Sum256([]byte(a.bookDir + "\x00" + browserID))
	name := hex.EncodeToString(digest[:]) + ".json"
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.profiles[name]
	if p == nil {
		p = &readerAIProfile{
			path: filepath.Join(a.storage, name), pending: make(map[string]*readerAILogin),
			failed: make(map[string]*readerAIProblem),
		}
		a.profiles[name] = p
	}
	return p
}

func (p *readerAIProfile) load() error {
	if p.loaded {
		return nil
	}
	info, err := os.Lstat(p.path)
	if errors.Is(err, fs.ErrNotExist) {
		p.loaded = true
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 256*1024 ||
		(runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		return errors.New("invalid reader credential file")
	}
	data, err := os.ReadFile(p.path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &p.record); err != nil {
		return err
	}
	p.loaded = true
	return nil
}

// save commits a complete replacement so a rotated token and its expiry are never saved separately.
func (p *readerAIProfile) save(updated readerAIRecord) error {
	dir := filepath.Dir(p.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		return errors.New("invalid reader credential directory")
	}
	data, err := json.Marshal(updated) //nolint:gosec // Persisted only in an owner-only local file, never in an HTTP response.
	if err != nil {
		return err
	}
	if err := utils.WriteFileAtomic(p.path, data, 0o600); err != nil {
		return err
	}
	p.record = updated
	p.loaded = true
	p.dirty = false
	return nil
}

func (r *readerAIRecord) setChatGPT(id string, credentials *readerai.ChatGPTCredentials) {
	r.ChatGPT = maps.Clone(r.ChatGPT)
	if r.ChatGPT == nil {
		r.ChatGPT = make(map[string]*readerai.ChatGPTCredentials)
	}
	r.ChatGPT[id] = credentials
}

func readerAIAccountID(clientID string) string {
	digest := sha256.Sum256([]byte(clientID))
	return hex.EncodeToString(digest[:])
}

func (p *readerAIProfile) stopChatRequests() {
	if p.cancelChat != nil {
		p.cancelChat()
		p.cancelChat = nil
		p.chatCtx = nil
	}
}

func (p *readerAIProfile) chatRequest(ctx context.Context) (context.Context, func()) {
	if p.chatCtx == nil {
		p.chatCtx, p.cancelChat = context.WithCancel(context.Background())
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(p.chatCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

func readerAIHostID() string {
	id := [16]byte{}
	readerAIRandom(id[:])
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}
