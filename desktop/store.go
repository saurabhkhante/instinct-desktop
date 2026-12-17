package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/zalando/go-keyring"
)

const (
	appDirName      = "Instinct Desktop"
	keyringService  = "instinct-desktop"
	keyringAccount  = "session"
	sessionFileName = "session.json" // fallback when no OS keychain is available
)

// savedSession is what we persist between launches.
type savedSession struct {
	Cookies map[string]string `json:"cookies"`
	Source  string            `json:"source"`
}

type windowState struct {
	Width  int  `json:"width"`
	Height int  `json:"height"`
	X      int  `json:"x"`
	Y      int  `json:"y"`
	Saved  bool `json:"saved"`
}

type config struct {
	Notifications bool        `json:"notifications"`
	Window        windowState `json:"window"`
	Panel         string      `json:"panel"` // "", "right", "left" (docked to a screen edge) or "menubar"
}

type store struct {
	mu  sync.Mutex
	dir string
	cfg config
}

func openStore() *store {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	s := &store{dir: filepath.Join(base, appDirName), cfg: config{Notifications: true}}
	_ = os.MkdirAll(s.dir, 0o700)
	if b, err := os.ReadFile(filepath.Join(s.dir, "config.json")); err == nil {
		_ = json.Unmarshal(b, &s.cfg)
	}
	return s
}

func (s *store) settings() config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func (s *store) update(f func(*config)) {
	s.mu.Lock()
	f(&s.cfg)
	b, _ := json.MarshalIndent(s.cfg, "", "  ")
	s.mu.Unlock()
	_ = writeFileAtomic(filepath.Join(s.dir, "config.json"), b, 0o600)
}

// ---- session (OS keychain, with a 0600 file as a fallback) ---------------------

func (s *store) loadSession() (*savedSession, error) {
	raw, err := keyring.Get(keyringService, keyringAccount)
	if errors.Is(err, keyring.ErrNotFound) {
		raw, err = "", nil
	}
	if err != nil || raw == "" {
		// No keychain (e.g. Linux without a Secret Service) or nothing there.
		b, ferr := os.ReadFile(filepath.Join(s.dir, sessionFileName))
		if ferr != nil {
			return nil, nil
		}
		raw = string(b)
	}
	var ss savedSession
	if err := json.Unmarshal([]byte(raw), &ss); err != nil || ss.Cookies[sessionCookie] == "" {
		return nil, nil
	}
	return &ss, nil
}

func (s *store) saveSession(ss savedSession) error {
	b, err := json.Marshal(ss)
	if err != nil {
		return err
	}
	if err := keyring.Set(keyringService, keyringAccount, string(b)); err == nil {
		_ = os.Remove(filepath.Join(s.dir, sessionFileName))
		return nil
	}
	return writeFileAtomic(filepath.Join(s.dir, sessionFileName), b, 0o600)
}

func (s *store) clearSession() {
	_ = keyring.Delete(keyringService, keyringAccount)
	_ = os.Remove(filepath.Join(s.dir, sessionFileName))
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, perm); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}
