//go:build darwin

package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/browserutils/sqlite3"
)

// Chromium-based browsers kooky doesn't cover. Each keeps its cookie key in
// the login keychain under "<Name> Safe Storage".
var extraBrowsers = []struct {
	name, dir, keychain string
}{
	{"arc", "Arc/User Data", "Arc Safe Storage"},
	{"vivaldi", "Vivaldi", "Vivaldi Safe Storage"},
}

func extraChromiumSessions(errs *[]error) []browserCandidate {
	home, _ := os.UserHomeDir()
	var out []browserCandidate
	for _, b := range extraBrowsers {
		root := filepath.Join(home, "Library", "Application Support", b.dir)
		profiles, _ := filepath.Glob(filepath.Join(root, "*", "Cookies"))
		for _, f := range profiles {
			profile := filepath.Base(filepath.Dir(f))
			if profile != "Default" && !strings.HasPrefix(profile, "Profile ") {
				continue
			}
			label := browserLabel(b.name, profile)
			cookies, err := readChromiumMac(f, b.keychain)
			if err != nil {
				*errs = append(*errs, fmt.Errorf("%s: %w", label, err))
				continue
			}
			if cookies[sessionCookie] != "" {
				out = append(out, browserCandidate{Source: label, Cookies: cookies})
			}
		}
	}
	return out
}

type rawCookie struct {
	name      string
	encrypted []byte
	plain     string
}

// readChromiumMac returns the Instinct cookies from a Chromium cookie DB.
// The keychain (which may prompt) is only consulted if there is something to
// decrypt.
func readChromiumMac(file, keychainService string) (map[string]string, error) {
	tmp, cleanup, err := copyCookieDB(file)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	db, err := sqlite3.Open(tmp)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	var dbVersion int64
	_ = visitRows(db, "meta", func(col func(string) any) error {
		if asString(col("key")) == "version" {
			dbVersion, _ = strconv.ParseInt(asString(col("value")), 10, 64)
		}
		return nil
	})

	nowChrome := time.Now().UnixMicro() + 11644473600*1_000_000 // µs since 1601
	var found []rawCookie
	err = visitRows(db, "cookies", func(col func(string) any) error {
		host := strings.TrimPrefix(asString(col("host_key")), ".")
		if host != "instinct.com" && !strings.HasSuffix(host, ".instinct.com") {
			return nil
		}
		name := asString(col("name"))
		if name != sessionCookie && name != gatedCookie {
			return nil
		}
		if exp := asInt(col("expires_utc")); exp != 0 && exp < nowChrome {
			return nil
		}
		found = append(found, rawCookie{name: name, encrypted: asBytes(col("encrypted_value")), plain: asString(col("value"))})
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var key []byte
	for _, c := range found {
		if len(c.encrypted) == 0 {
			if c.plain != "" {
				out[c.name] = c.plain
			}
			continue
		}
		if key == nil {
			pw, err := exec.Command("/usr/bin/security", "find-generic-password", "-w", "-s", keychainService).Output()
			if err != nil {
				return nil, fmt.Errorf("couldn't read %q from the keychain: %w", keychainService, err)
			}
			key, err = pbkdf2.Key(sha1.New, strings.TrimSpace(string(pw)), []byte("saltysalt"), 1003, 16)
			if err != nil {
				return nil, err
			}
		}
		v, err := decryptChromiumMac(c.encrypted, key, dbVersion)
		if err != nil {
			return nil, err
		}
		out[c.name] = v
	}
	return out, nil
}

func decryptChromiumMac(enc, key []byte, dbVersion int64) (string, error) {
	if !bytes.HasPrefix(enc, []byte("v10")) {
		return "", errors.New("unsupported cookie encryption")
	}
	enc = enc[3:]
	if len(enc) == 0 || len(enc)%aes.BlockSize != 0 {
		return "", errors.New("malformed encrypted cookie")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	iv := bytes.Repeat([]byte(" "), aes.BlockSize)
	out := make([]byte, len(enc))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, enc)
	pad := int(out[len(out)-1])
	if pad < 1 || pad > aes.BlockSize || pad > len(out) {
		return "", errors.New("bad padding (wrong keychain key?)")
	}
	out = out[:len(out)-pad]
	// DB version 24+ prefixes the plaintext with SHA-256(host_key).
	if dbVersion >= 24 && len(out) >= 32 {
		out = out[32:]
	}
	return string(out), nil
}

func visitRows(db *sqlite3.DbFile, table string, f func(col func(string) any) error) error {
	idx := map[string]int{}
	ok := false
	for _, t := range db.Tables() {
		if t.Name() == table {
			ok = true
			for i, c := range t.Columns() {
				if _, seen := idx[c.Name()]; !seen {
					idx[c.Name()] = i
				}
			}
		}
	}
	if !ok {
		return fmt.Errorf("no %q table", table)
	}
	return db.VisitTableRecords(table, func(_ *int64, rec sqlite3.Record) error {
		return f(func(name string) any {
			i, ok := idx[name]
			if !ok || i >= len(rec.Values) {
				return nil
			}
			return rec.Values[i]
		})
	})
}

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	}
	return ""
}

func asBytes(v any) []byte {
	switch x := v.(type) {
	case []byte:
		return x
	case string:
		return []byte(x)
	}
	return nil
}

func asInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int32:
		return int64(x)
	case int16:
		return int64(x)
	case int8:
		return int64(x)
	case int:
		return int64(x)
	case uint64:
		return int64(x)
	case float64:
		return int64(x)
	}
	return 0
}
