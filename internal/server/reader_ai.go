package server

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yeasy/mdpress/internal/readerai"
)

// readerCloudScript adds cloud connections to the question tool of a site.
//
//go:embed assets/reader_cloud.js
var readerCloudScript string

const readerAIPath = "/__mdpress_reader_ai"
const readerCloudAssets = `<script defer src="` + readerAIPath + `.js"></script>`

type ReaderAI struct {
	bookDir   string
	storage   string
	base      string // see Server.BasePath
	chatGPT   *readerai.ChatGPT
	providers *readerai.Providers

	keys     readerAIKeys
	mu       sync.Mutex
	profiles map[string]*readerAIProfile
}

// NewReaderAI wires cloud inference for a trusted local book. It does not open
// browser sessions or read or create credential files until a reader uses it.
func NewReaderAI(bookDir string) *ReaderAI {
	root, err := os.UserConfigDir()
	if err != nil {
		return nil
	}
	if real, err := filepath.EvalSymlinks(bookDir); err == nil {
		bookDir = real
	}
	return &ReaderAI{
		bookDir: bookDir, storage: filepath.Join(root, "mdpress", "reader-ai"),
		chatGPT: readerai.NewChatGPT(nil), providers: readerai.NewProviders(nil),
		profiles: make(map[string]*readerAIProfile),
	}
}

type readerAIProblem struct {
	Code    string `json:"code"`
	Message string `json:"error"`
	status  int
}

func readerAIError(status int, code, message string) *readerAIProblem {
	if status < 400 || status > 599 {
		switch code {
		case "authorization", "sign_in", "subscription_sharing_invalid_user":
			status = http.StatusUnauthorized
		case "plan_permission", "subscription_sharing_user_not_eligible", "access_denied", "denied":
			status = http.StatusForbidden
		case "subscription_sharing_usage_limit_exceeded", "rate_limit":
			status = http.StatusTooManyRequests
		case "callback", "invalid_callback", "key", "model", "choose_model":
			status = http.StatusBadRequest
		default:
			status = http.StatusBadGateway
		}
	}
	return &readerAIProblem{Code: code, Message: message, status: status}
}

func readerAIBadRequest(message string) *readerAIProblem {
	return readerAIError(http.StatusBadRequest, "request", message)
}

func readerAIStorageError() *readerAIProblem {
	return readerAIError(http.StatusInternalServerError, "storage", "Could not access the credentials saved on this computer.")
}

func readerAIRandom(data []byte) {
	// crypto/rand.Read fills or terminates on RNG failure.
	_, _ = rand.Read(data)
}

func readerAIProviderError(err error) *readerAIProblem {
	var provider *readerai.ProviderError
	if errors.As(err, &provider) {
		return readerAIError(provider.StatusCode, provider.Code, provider.Error())
	}
	var chatGPT *readerai.ChatGPTError
	if errors.As(err, &chatGPT) {
		return readerAIError(chatGPT.StatusCode, chatGPT.Code, chatGPT.Error())
	}
	return readerAIError(http.StatusBadGateway, "network", "The provider could not complete this request.")
}

func readerAIReply(w http.ResponseWriter, value any, problem *readerAIProblem) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if problem != nil {
		w.WriteHeader(problem.status)
		value = problem
	}
	_ = json.NewEncoder(w).Encode(value)
}

func readerAIRequest(r *http.Request) (string, bool) {
	if !editorLocalRequest(r) || r.Header.Get("X-Forwarded-Proto") != "" {
		return "", false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return "", false
	}
	origin := r.Header.Get("Origin")
	if (r.Method == http.MethodPost || origin != "") && origin != "http://"+r.Host {
		return "", false
	}
	id := r.Header.Get("X-Mdpress-Reader")
	if len(id) != 64 || strings.ToLower(id) != id {
		return "", false
	}
	_, err := hex.DecodeString(id)
	return id, err == nil
}

func (a *ReaderAI) register(ctx context.Context, mux *http.ServeMux) {
	mux.Handle("GET "+readerAIPath+".js", securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !editorLocalRequest(r) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = io.WriteString(w, underBase(readerCloudScript, a.base))
	})))
	for _, endpoint := range []string{"status", "login", "activate", "cancel", "disconnect", "key", "models", "ask"} {
		method := http.MethodPost
		if endpoint == "status" {
			method = http.MethodGet
		}
		mux.HandleFunc(method+" "+readerAIPath+"/"+endpoint, func(w http.ResponseWriter, r *http.Request) {
			id, ok := readerAIRequest(r)
			if !ok {
				readerAIReply(w, nil, readerAIError(http.StatusForbidden, "local", "Open this book in the local preview to connect a provider."))
				return
			}
			var input readerAIInput
			if method == http.MethodPost {
				kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
				if kind != "application/json" {
					readerAIReply(w, nil, readerAIBadRequest("Expected a JSON request."))
					return
				}
				decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 96*1024))
				decoder.DisallowUnknownFields()
				var extra any
				if decoder.Decode(&input) != nil || decoder.Decode(&extra) != io.EOF {
					readerAIReply(w, nil, readerAIBadRequest("Invalid reading assistant request."))
					return
				}
			}
			result, problem := a.handle(ctx, r.Context(), a.profile(id), endpoint, input)
			readerAIReply(w, result, problem)
		})
	}
}

type readerAIInput struct {
	readerai.Question
	Route     string `json:"route"`
	AccountID string `json:"accountId"`
	Provider  string `json:"provider"`
	Key       string `json:"key"`
	Model     string `json:"model"`
}

type readerAIAccount struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Connected  bool   `json:"connected"`
	Authorized bool   `json:"authorized"`
}

type readerAIConnectionStatus struct {
	Connected  bool              `json:"connected"`
	Authorized *bool             `json:"authorized,omitempty"`
	Account    string            `json:"account,omitempty"`
	AccountID  string            `json:"accountId,omitempty"`
	Accounts   []readerAIAccount `json:"accounts,omitempty"`
	Provider   string            `json:"provider,omitempty"`
	Pending    bool              `json:"pending,omitempty"`
	Error      string            `json:"error,omitempty"`
	Code       string            `json:"code,omitempty"`
}

func (p *readerAIProfile) status() map[string]readerAIConnectionStatus {
	result := map[string]readerAIConnectionStatus{
		"chatgpt":    {},
		"openrouter": {Connected: p.record.OpenRouter != ""},
		"api":        {Connected: p.record.APIKey != "", Provider: p.record.KeyProvider},
	}
	chatGPT := readerAIConnectionStatus{AccountID: p.record.ActiveAccount}
	for id, credentials := range p.record.ChatGPT {
		connected := credentials.AccessToken != ""
		authorized := credentials.PermitsPlan()
		chatGPT.Accounts = append(chatGPT.Accounts, readerAIAccount{
			ID: id, Label: credentials.Account, Connected: connected, Authorized: authorized,
		})
		if id == chatGPT.AccountID {
			chatGPT.Account, chatGPT.Connected, chatGPT.Authorized = credentials.Account, connected, &authorized
		}
	}
	sort.Slice(chatGPT.Accounts, func(i, j int) bool {
		return chatGPT.Accounts[i].Label < chatGPT.Accounts[j].Label ||
			(chatGPT.Accounts[i].Label == chatGPT.Accounts[j].Label && chatGPT.Accounts[i].ID < chatGPT.Accounts[j].ID)
	})
	result["chatgpt"] = chatGPT
	for _, route := range []string{"chatgpt", "openrouter"} {
		value := result[route]
		value.Pending = p.pending[route] != nil
		if failed := p.failed[route]; failed != nil {
			value.Error, value.Code = failed.Message, failed.Code
		}
		result[route] = value
	}
	return result
}

func (a *ReaderAI) handle(serverCtx, requestCtx context.Context, p *readerAIProfile, endpoint string, input readerAIInput) (any, *readerAIProblem) {
	p.mu.Lock()
	if err := p.load(); err != nil {
		p.mu.Unlock()
		return nil, readerAIStorageError()
	}
	if endpoint == "status" {
		status := p.status()
		p.mu.Unlock()
		return status, nil
	}
	p.mu.Unlock()

	if endpoint == "key" {
		if !readerai.IsKeyProvider(input.Provider) || input.Key == "" || len(input.Key) > 4096 ||
			strings.IndexFunc(input.Key, func(c rune) bool { return c < 33 || c > 126 }) >= 0 {
			return nil, readerAIBadRequest("Choose a provider and enter its API key.")
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		models, err := a.providers.Models(requestCtx, input.Provider, input.Key)
		if err != nil {
			return nil, readerAIProviderError(err)
		}
		record := p.record
		record.KeyProvider, record.APIKey = input.Provider, input.Key
		if err := p.save(record); err != nil {
			return nil, readerAIStorageError()
		}
		return modelResult(models, readerai.DefaultKeyModel(input.Provider)), nil
	}

	switch input.Route {
	case "chatgpt", "openrouter", "api":
	default:
		return nil, readerAIBadRequest("Choose a connected provider.")
	}
	switch endpoint {
	case "login":
		if input.Route != "api" {
			return a.beginLogin(serverCtx, p, input.Route, input.AccountID)
		}
	case "activate":
		if input.Route == "chatgpt" {
			return p.activateChatGPT(input.AccountID)
		}
	case "cancel":
		p.mu.Lock()
		if p.pending[input.Route] != nil {
			p.stopLogin(input.Route)
			p.failed[input.Route] = readerAIError(http.StatusGone, "canceled", "Sign-in was canceled.")
		}
		p.mu.Unlock()
		return struct{}{}, nil
	case "disconnect":
		return a.disconnect(requestCtx, p, input)
	case "models":
		return a.generate(requestCtx, p, input, false)
	case "ask":
		if !validReaderQuestion(input.Question) || input.Model == "" || len(input.Model) > 240 ||
			strings.ContainsAny(input.Model, "\r\n\t ") || strings.IndexFunc(input.Model, unicode.IsControl) >= 0 {
			return nil, readerAIBadRequest("Enter a question and select a valid model.")
		}
		return a.generate(requestCtx, p, input, true)
	}
	return nil, readerAIBadRequest("This provider does not support account sign-in.")
}

func validReaderQuestion(question readerai.Question) bool {
	if (question.Language != "zh" && question.Language != "en") || strings.TrimSpace(question.Text) == "" ||
		utf8.RuneCountInString(question.Text) > 2500 || len(question.Excerpts) == 0 || len(question.Excerpts) > 4 {
		return false
	}
	for _, excerpt := range question.Excerpts {
		if utf8.RuneCountInString(excerpt.Title) > 1500 || strings.TrimSpace(excerpt.Text) == "" ||
			utf8.RuneCountInString(excerpt.Text) > 1200 {
			return false
		}
	}
	return true
}

func modelResult(models []readerai.Model, defaultModel string) any {
	return struct {
		Models       []readerai.Model `json:"models"`
		DefaultModel string           `json:"defaultModel,omitempty"`
	}{models, defaultModel}
}

func (p *readerAIProfile) activateChatGPT(id string) (any, *readerAIProblem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	record := p.record
	if credentials := record.ChatGPT[id]; credentials == nil || credentials.AccessToken == "" || !credentials.PermitsPlan() {
		return nil, readerAIError(http.StatusUnauthorized, "sign_in", "Sign in to this ChatGPT account and allow use of its plan.")
	}
	if record.ActiveAccount != id {
		record.ActiveAccount = id
		if err := p.save(record); err != nil {
			return nil, readerAIStorageError()
		}
		p.stopChatRequests()
	}
	return struct{}{}, nil
}

func readerAIAccountChanged() *readerAIProblem {
	return readerAIError(http.StatusConflict, "account_changed", "The selected ChatGPT account changed. Choose a model again.")
}

func (a *ReaderAI) generate(ctx context.Context, p *readerAIProfile, input readerAIInput, ask bool) (any, *readerAIProblem) {
	if input.Route == "chatgpt" {
		return a.generateChatGPT(ctx, p, input, ask)
	}
	p.mu.Lock()
	record := p.record
	p.mu.Unlock()
	provider, key := "openrouter", record.OpenRouter
	if input.Route == "api" {
		provider, key = record.KeyProvider, record.APIKey
		if ask && input.Provider != provider {
			return nil, readerAIError(http.StatusConflict, "connection_changed", "The configured API provider changed. Choose a model again.")
		}
	}
	if key == "" {
		return nil, readerAIError(http.StatusUnauthorized, "authorization", "Connect the selected provider in reading assistant settings.")
	}
	if ask {
		text, err := a.providers.Answer(ctx, provider, key, input.Model, input.Question)
		return readerAIAnswer(text, err)
	}
	models, err := a.providers.Models(ctx, provider, key)
	if err != nil {
		return nil, readerAIProviderError(err)
	}
	return modelResult(models, readerai.DefaultKeyModel(provider)), nil
}

func (a *ReaderAI) generateChatGPT(ctx context.Context, p *readerAIProfile, input readerAIInput, ask bool) (any, *readerAIProblem) {
	p.mu.Lock()
	id := p.record.ActiveAccount
	if id == "" || input.AccountID != id {
		p.mu.Unlock()
		return nil, readerAIAccountChanged()
	}
	if p.dirty && p.save(p.record) != nil {
		p.mu.Unlock()
		return nil, readerAIStorageError()
	}
	record := p.record
	credentials := record.ChatGPT[id]
	if credentials == nil || credentials.AccessToken == "" || !credentials.PermitsPlan() {
		p.mu.Unlock()
		return nil, readerAIError(http.StatusUnauthorized, "plan", "Sign in and allow this reader to use your ChatGPT plan.")
	}
	latest, err := a.chatGPT.Refresh(ctx, credentials)
	if err != nil {
		problem := p.chatGPTFailure(id, credentials, err)
		p.mu.Unlock()
		return nil, problem
	}
	if latest != credentials {
		record.setChatGPT(id, latest)
		if err := p.save(record); err != nil {
			// The previous refresh token may already be invalid. Retry saving the
			// replacement before making any more requests for this account.
			p.record, p.dirty = record, true
			p.mu.Unlock()
			return nil, readerAIStorageError()
		}
	}
	ctx, done := p.chatRequest(ctx)
	p.mu.Unlock()
	defer done()

	var result any
	if ask {
		var answer string
		answer, err = a.chatGPT.Answer(ctx, latest, input.Model, input.Question)
		result = readerAIAnswerBody{Answer: answer}
	} else {
		var models []readerai.Model
		models, err = a.chatGPT.Models(ctx, latest)
		result = modelResult(models, "")
	}
	if ctx.Err() != nil {
		return nil, readerAIAccountChanged()
	}
	if err != nil {
		p.mu.Lock()
		defer p.mu.Unlock()
		return nil, p.chatGPTFailure(id, latest, err)
	}
	return result, nil
}

func chatGPTSignedOut(credentials *readerai.ChatGPTCredentials) *readerai.ChatGPTCredentials {
	return &readerai.ChatGPTCredentials{ClientID: credentials.ClientID, Subject: credentials.Subject,
		Email: credentials.Email, Account: credentials.Account}
}

func (p *readerAIProfile) chatGPTFailure(id string, credentials *readerai.ChatGPTCredentials, err error) *readerAIProblem {
	problem := readerAIProviderError(err)
	if (problem.Code == "sign_in" || problem.Code == "subscription_sharing_invalid_user") && p.record.ChatGPT[id] == credentials {
		record := p.record
		record.setChatGPT(id, chatGPTSignedOut(credentials))
		if id == record.ActiveAccount {
			p.stopChatRequests()
		}
		if err := p.save(record); err != nil {
			p.record, p.dirty = record, true
			return readerAIStorageError()
		}
	}
	return problem
}

type readerAIAnswerBody struct {
	Answer string `json:"answer"`
}

func readerAIAnswer(text string, err error) (any, *readerAIProblem) {
	if err != nil {
		return nil, readerAIProviderError(err)
	}
	return readerAIAnswerBody{Answer: text}, nil
}

func (a *ReaderAI) disconnect(ctx context.Context, p *readerAIProfile, input readerAIInput) (any, *readerAIProblem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	record := p.record
	revoked := true
	switch input.Route {
	case "chatgpt":
		id := record.ActiveAccount
		credentials := record.ChatGPT[id]
		if id == "" || input.AccountID != id || credentials == nil {
			return nil, readerAIAccountChanged()
		}
		p.stopChatRequests()
		revoked = a.revokeChatGPT(ctx, credentials)
		record.setChatGPT(id, chatGPTSignedOut(credentials))
	case "openrouter":
		record.OpenRouter = ""
	case "api":
		record.KeyProvider, record.APIKey = "", ""
	}
	p.stopLogin(input.Route)
	delete(p.failed, input.Route)
	if err := p.save(record); err != nil {
		if input.Route == "chatgpt" {
			p.record, p.dirty = record, true
		}
		return nil, readerAIStorageError()
	}
	return struct {
		RevocationUnconfirmed bool `json:"revocationUnconfirmed,omitempty"`
	}{!revoked}, nil
}

func (a *ReaderAI) revokeChatGPT(ctx context.Context, credentials *readerai.ChatGPTCredentials) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	err := a.chatGPT.Revoke(ctx, credentials)
	var issue *readerai.ChatGPTError
	if errors.As(err, &issue) && (issue.Code == "unavailable" || issue.StatusCode >= 500) {
		timer := time.NewTimer(350 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
			err = a.chatGPT.Revoke(ctx, credentials)
		}
	}
	return err == nil
}
