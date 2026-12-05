package bookshare

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	activeLease  = 30 * time.Second
	hiddenLease  = time.Minute
	handoffLease = 8 * time.Second
	refreshSlot  = 4 * time.Second
	maxTabs      = 16
	maxReaders   = 512
	maxClients   = 1024
)

type tabLease struct {
	until    time.Time
	sequence int
	hidden   bool
}

type browser struct {
	id       int
	address  netip.Addr
	joined   time.Time
	updated  time.Time
	closedAt time.Time
	closedID string
	tabs     map[string]tabLease
}

type clientWindow struct {
	expires time.Time
	total   int
	starts  int
}

type visitors struct {
	mu         sync.Mutex
	browsers   map[string]*browser
	windows    map[netip.Addr]clientWindow
	changed    chan struct{}
	maximum    int
	lastID     int
	active     int
	generation int
}

func newVisitors(maximum int) *visitors {
	return &visitors{
		browsers: make(map[string]*browser),
		windows:  make(map[netip.Addr]clientWindow),
		changed:  make(chan struct{}, 1),
		maximum:  maximum,
	}
}

type visitRequest struct {
	Tab      string `json:"tab"`
	Prior    string `json:"prior"`
	Key      string `json:"key"`
	Sequence int    `json:"sequence"`
}

var (
	errInvitation = errors.New("a valid invitation is required")
	errCapacity   = errors.New("all reader places are occupied")
	errNoVisit    = errors.New("confirm to begin reading again")
	errTabs       = errors.New("too many reader tabs")
)

func randomCode(length int) (string, error) {
	data := make([]byte, length)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func validTab(value string) bool {
	return len(value) == 32 && strings.IndexFunc(value, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'a' || r > 'f')
	}) == -1
}

func (v *visitors) rateAllowed(address netip.Addr, opening bool, now time.Time) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	window, exists := v.windows[address]
	if !window.expires.After(now) {
		if !exists && len(v.windows) >= maxClients {
			for remote, current := range v.windows {
				if !current.expires.After(now) {
					delete(v.windows, remote)
				}
			}
			if len(v.windows) >= maxClients {
				return false
			}
		}
		window = clientWindow{expires: now.Add(time.Minute)}
	}
	if window.total >= 240 || (opening && window.starts >= 24) {
		return false
	}
	window.total++
	if opening {
		window.starts++
	}
	v.windows[address] = window
	return true
}

func (v *visitors) serving(address netip.Addr, cookie string, now time.Time) bool {
	if cookie == "" {
		return false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	entry := v.browsers[cookie]
	if entry == nil || entry.address != address {
		return false
	}
	for _, tab := range entry.tabs {
		if tab.until.After(now) {
			return true
		}
	}
	return false
}

func (v *visitors) change(operation string, address netip.Addr, cookie, code string, request visitRequest, now time.Time) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.prune(now)

	entry := v.browsers[cookie]
	if entry != nil && entry.address != address {
		entry = nil
	}
	if operation == "start" && entry == nil {
		if subtle.ConstantTimeCompare([]byte(code), []byte(request.Key)) != 1 {
			return "", errInvitation
		}
		if v.active >= v.maximum {
			return "", errCapacity
		}
		v.lastID++
		entry = &browser{id: v.lastID, address: address, updated: now, tabs: make(map[string]tabLease)}
		v.saveBrowser(cookie, entry)
	} else if entry == nil {
		return "", errNoVisit
	}

	old, exists := entry.tabs[request.Tab]
	if exists && request.Sequence <= old.sequence {
		return "", nil
	}
	switch operation {
	case "start", "visible", "reload":
		if len(entry.tabs) == 0 {
			if operation != "start" && (operation != "reload" || entry.closedID == "" ||
				entry.closedID != request.Prior || !entry.closedAt.Add(refreshSlot).After(now)) {
				return "", errNoVisit
			}
			if v.active >= v.maximum {
				return "", errCapacity
			}
			entry.joined = now
			entry.closedID = ""
			v.active++
			v.notify()
		}
		// A new document takes over the previous document's tab lease during
		// normal chapter navigation and refresh. A delayed close for that
		// previous document has no effect on the new lease.
		if request.Prior != request.Tab {
			delete(entry.tabs, request.Prior)
		}
		if !exists && len(entry.tabs) >= maxTabs {
			return "", errTabs
		}
		entry.tabs[request.Tab] = tabLease{until: now.Add(activeLease), sequence: request.Sequence}
		entry.updated = now
		if operation == "start" {
			return cookie, nil
		}
	case "hidden", "handoff":
		if !exists {
			return "", errNoVisit
		}
		if operation == "handoff" {
			old.until = now.Add(handoffLease)
		} else if !old.hidden {
			old.until = now.Add(hiddenLease)
			old.hidden = true
		}
		old.sequence = request.Sequence
		entry.tabs[request.Tab] = old
	case "close":
		if exists {
			delete(entry.tabs, request.Tab)
			if len(entry.tabs) == 0 {
				entry.closedAt = now
				entry.closedID = request.Tab
				v.active--
				v.notify()
			}
		}
	}
	return "", nil
}

func (v *visitors) saveBrowser(cookie string, entry *browser) {
	if len(v.browsers) >= maxReaders {
		var oldest string
		var lastActivity time.Time
		for key, candidate := range v.browsers {
			if len(candidate.tabs) == 0 && (oldest == "" || candidate.updated.Before(lastActivity)) {
				oldest = key
				lastActivity = candidate.updated
			}
		}
		delete(v.browsers, oldest)
	}
	v.browsers[cookie] = entry
}

// prune is called with the lock held so admission and expiry are atomic.
func (v *visitors) prune(now time.Time) {
	if v.active == 0 {
		return
	}
	for _, entry := range v.browsers {
		wasActive := len(entry.tabs) > 0
		for key, tab := range entry.tabs {
			if !tab.until.After(now) {
				delete(entry.tabs, key)
			}
		}
		if wasActive && len(entry.tabs) == 0 {
			entry.closedID = ""
			v.active--
			v.notify()
		}
	}
}

func (v *visitors) notify() {
	v.generation++
	select {
	case v.changed <- struct{}{}:
	default:
	}
}

func (v *visitors) snapshot(last int, now time.Time) (int, []Visitor) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.prune(now)
	if last == v.generation {
		return last, nil
	}
	result := make([]Visitor, 0, v.active)
	for _, entry := range v.browsers {
		if len(entry.tabs) > 0 {
			result = append(result, Visitor{ID: entry.id, JoinedAt: entry.joined.Unix()})
		}
	}
	slices.SortFunc(result, func(a, b Visitor) int { return a.ID - b.ID })
	return v.generation, result
}
