package server

import (
	"context"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"
)

type readerAILogin struct {
	cancel     context.CancelFunc
	processing bool
}

func (p *readerAIProfile) stopLogin(route string) {
	if login := p.pending[route]; login != nil {
		delete(p.pending, route)
		login.cancel()
	}
}

func (a *ReaderAI) beginLogin(parent context.Context, p *readerAIProfile, route, accountID string) (any, *readerAIProblem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending[route] != nil {
		return nil, readerAIError(http.StatusConflict, "pending", "A provider sign-in is already in progress.")
	}
	record := p.record
	previous := record.ChatGPT[accountID]
	if route == "chatgpt" && accountID != "" && previous == nil {
		return nil, readerAIBadRequest("Choose a saved ChatGPT account.")
	}
	if route == "chatgpt" && record.HostID == "" {
		record.HostID = readerAIHostID()
		if err := p.save(record); err != nil {
			return nil, readerAIStorageError()
		}
	}

	listener, err := (&net.ListenConfig{}).Listen(parent, "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, readerAIError(http.StatusInternalServerError, "callback", "Could not open the local sign-in callback.")
	}
	host := listener.Addr().String()
	var path, address, state string
	var finish func(context.Context, url.Values) (func(*readerAIRecord) error, error)
	if route == "chatgpt" {
		path = "/auth/callback"
		attempt, authURL, err := a.chatGPT.Begin(record.HostID, "http://"+host+path, previous)
		if err != nil {
			_ = listener.Close()
			return nil, readerAIProviderError(err)
		}
		address, state = authURL, attempt.State
		finish = func(ctx context.Context, query url.Values) (func(*readerAIRecord) error, error) {
			credentials, err := a.chatGPT.Finish(ctx, attempt, query)
			return func(record *readerAIRecord) error {
				id := readerAIAccountID(credentials.ClientID)
				if existing := record.ChatGPT[id]; existing != nil && existing.Subject != credentials.Subject {
					return errors.New("ChatGPT registration identity changed")
				}
				record.setChatGPT(id, credentials)
				record.ActiveAccount = id
				return nil
			}, err
		}
	} else {
		token := make([]byte, 24)
		readerAIRandom(token)
		path = "/auth/" + hex.EncodeToString(token)
		attempt, authURL, err := a.providers.BeginOpenRouter("http://" + host + path)
		if err != nil {
			_ = listener.Close()
			return nil, readerAIProviderError(err)
		}
		address, state = authURL, attempt.State
		finish = func(ctx context.Context, query url.Values) (func(*readerAIRecord) error, error) {
			key, err := a.providers.FinishOpenRouter(ctx, attempt, query)
			return func(record *readerAIRecord) error { record.OpenRouter = key; return nil }, err
		}
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	login := &readerAILogin{cancel: cancel}
	p.pending[route] = login
	delete(p.failed, route)

	callback := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      25 * time.Second,
		MaxHeaderBytes:    16 * 1024,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			if r.Host != host || r.URL.Path != path || r.Method != http.MethodGet || !editorLocalRequest(r) {
				http.NotFound(w, r)
				return
			}
			query := r.URL.Query()
			states := query["state"]
			// OpenRouter omits state when denied. Its random callback path still binds that attempt.
			bound := len(states) == 1 && states[0] == state
			boundDenial := route == "openrouter" && len(states) == 0 && query.Get("error") == "access_denied"
			if !bound && !boundDenial {
				http.Error(w, "Invalid sign-in callback. / 登录回调无效。", http.StatusBadRequest)
				return
			}
			p.mu.Lock()
			if p.pending[route] != login || login.processing || ctx.Err() != nil {
				p.mu.Unlock()
				http.Error(w, "This sign-in is no longer pending. / 本次登录已结束。", http.StatusGone)
				return
			}
			login.processing = true
			p.mu.Unlock()

			update, err := finish(ctx, query)
			p.mu.Lock()
			if p.pending[route] != login || ctx.Err() != nil {
				p.mu.Unlock()
				http.Error(w, "This sign-in is no longer pending. / 本次登录已结束。", http.StatusGone)
				return
			}
			var problem *readerAIProblem
			if err != nil {
				problem = readerAIProviderError(err)
			} else {
				latest := p.record
				if err := update(&latest); err != nil {
					problem = readerAIError(http.StatusConflict, "account_changed", "This ChatGPT account does not match the saved connection.")
				} else if err := p.save(latest); err != nil {
					problem = readerAIStorageError()
				} else if route == "chatgpt" {
					p.stopChatRequests()
				}
			}
			if problem != nil {
				p.failed[route] = problem
			}
			delete(p.pending, route)
			p.mu.Unlock()
			defer cancel()
			if problem != nil {
				_, _ = w.Write([]byte("Sign-in did not complete. Return to mdPress to try again. / 登录未完成，请回到 mdPress。"))
			} else {
				_, _ = w.Write([]byte("Return to mdPress to choose a model. / 请回到 mdPress 选择模型。"))
			}
		}),
	}
	go func() {
		_ = callback.Serve(listener)
		cancel()
	}()
	go func() {
		<-ctx.Done()
		p.mu.Lock()
		if p.pending[route] == login {
			delete(p.pending, route)
			if parent.Err() == nil {
				p.failed[route] = readerAIError(http.StatusGone, "callback", "Sign-in ended. Start again in the reading assistant settings.")
			}
		}
		p.mu.Unlock()
		shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if callback.Shutdown(shutdown) != nil {
			_ = callback.Close()
		}
	}()
	return struct {
		URL string `json:"url"`
	}{address}, nil
}
