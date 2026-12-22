package server

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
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
	"github.com/zalando/go-keyring"
)

type readerAIRecord struct {
	HostID        string                                  `json:"hostId,omitempty"`
	ChatGPT       map[string]*readerai.ChatGPTCredentials `json:"chatgpt,omitempty"`
	ActiveAccount string                                  `json:"activeAccount,omitempty"`
	OpenRouter    string                                  `json:"openrouter,omitempty"`
	KeyProvider   string                                  `json:"keyProvider,omitempty"`
	APIKey        string                                  `json:"apiKey,omitempty"`
}

// The credential files are sealed with a key kept in the system keychain
// (the macOS Keychain, Windows Credential Manager or a Secret Service on
// Linux), so the tokens and API keys in them are not readable from the file
// alone. The key, not the credentials, goes in the keychain: a ChatGPT
// sign-in is larger than Windows and the macOS security tool accept for one
// item. Where no keychain answers, the files stay plain owner-only JSON.
const (
	maxReaderAIFileSize    = 256 * 1024
	readerAIKeyringService = "mdpress reader AI"
	readerAIKeyringUser    = "credential file key"
)

// readerAISealed is a credential file sealed with the keychain's key.
type readerAISealed struct {
	Sealed string `json:"sealed"` // base64 of the AES-GCM nonce and ciphertext
}

// readerAIKeys fetches the sealing key from the keychain once per server,
// creating it on first use. A keychain that fails is not asked again, so a
// machine without one does not wait on it for every save.
type readerAIKeys struct {
	mu    sync.Mutex
	tried bool
	aead  cipher.AEAD
	err   error
}

func (k *readerAIKeys) get() (cipher.AEAD, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.tried {
		return k.aead, k.err
	}
	k.tried = true
	encoded, err := keyring.Get(readerAIKeyringService, readerAIKeyringUser)
	if errors.Is(err, keyring.ErrNotFound) {
		key := make([]byte, 32)
		readerAIRandom(key)
		encoded = base64.StdEncoding.EncodeToString(key)
		err = keyring.Set(readerAIKeyringService, readerAIKeyringUser, encoded)
	}
	if err != nil {
		k.err = err
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(key) != 32 {
		k.err = errors.New("invalid reader credential key in the system keychain")
		return nil, k.err
	}
	block, err := aes.NewCipher(key)
	if err == nil {
		k.aead, err = cipher.NewGCM(block)
	}
	k.err = err
	return k.aead, err
}

type readerAIProfile struct {
	mu         sync.Mutex
	keys       *readerAIKeys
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
			keys: &a.keys, path: filepath.Join(a.storage, name), pending: make(map[string]*readerAILogin),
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
	if !info.Mode().IsRegular() || info.Size() > maxReaderAIFileSize ||
		(runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) {
		return errors.New("invalid reader credential file")
	}
	data, err := os.ReadFile(p.path)
	if err != nil {
		return err
	}
	var sealed readerAISealed
	if err := json.Unmarshal(data, &sealed); err != nil {
		return err
	}
	if sealed.Sealed != "" {
		aead, err := p.keys.get()
		if err != nil {
			return err
		}
		box, err := base64.StdEncoding.DecodeString(sealed.Sealed)
		if err != nil || len(box) < aead.NonceSize() {
			return errors.New("invalid reader credential file")
		}
		data, err = aead.Open(nil, box[:aead.NonceSize()], box[aead.NonceSize():], []byte(filepath.Base(p.path)))
		if err != nil {
			// The keychain's key was replaced, so the file can no longer be
			// read: the browser starts signed out, as on a new computer.
			p.loaded = true
			return nil
		}
	}
	if err := json.Unmarshal(data, &p.record); err != nil {
		return err
	}
	p.loaded = true
	// A file saved in plain JSON, by an older mdpress or while no keychain
	// answered, is sealed as soon as the keychain can hold the key.
	if sealed.Sealed == "" && (len(p.record.ChatGPT) > 0 || p.record.OpenRouter != "" || p.record.APIKey != "") {
		if _, err := p.keys.get(); err == nil {
			_ = p.save(p.record)
		}
	}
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
	if len(data) > maxReaderAIFileSize {
		return errors.New("reader credentials too large")
	}
	if aead, err := p.keys.get(); err == nil {
		box := make([]byte, aead.NonceSize())
		_, _ = rand.Read(box) // Fill the nonce prefix before appending the ciphertext.
		box = aead.Seal(box, box, data, []byte(filepath.Base(p.path)))
		if data, err = json.Marshal(readerAISealed{Sealed: base64.StdEncoding.EncodeToString(box)}); err != nil {
			return err
		}
	}
	// Sealing and base64 encoding can push a valid record past the load limit.
	if len(data) > maxReaderAIFileSize {
		return errors.New("reader credentials too large")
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
