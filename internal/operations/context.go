package operations

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type loginContext struct {
	Origin string `json:"origin"`
	Token  string `json:"token"`
}

func profilePath() (string, error) {
	root, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(root, "watchpost", "context.json"), nil
}
func loadLogin() (loginContext, error) {
	var v loginContext
	p, e := profilePath()
	if e != nil {
		return v, e
	}
	f, e := os.Open(p)
	if e != nil {
		return v, e
	}
	defer func() { _ = f.Close() }()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() {
		return v, errors.New("invalid CLI context")
	}
	e = json.NewDecoder(io.LimitReader(f, 16384)).Decode(&v)
	return v, e
}
func DefaultOrigin() string {
	if o := os.Getenv("WATCHPOST_URL"); o != "" {
		return o
	}
	if v, e := loadLogin(); e == nil {
		return v.Origin
	}
	return "http://127.0.0.1:8080"
}
func ContextClient(origin string) (Client, error) {
	token := os.Getenv("WATCHPOST_CLIENT_TOKEN")
	if token == "" {
		v, e := loadLogin()
		if e == nil && strings.TrimRight(origin, "/") == v.Origin {
			token = v.Token
		}
	}
	return NewClient(origin, token)
}
func SaveLogin(origin, token string) error {
	if token == "" || len(token) > 8192 {
		return errors.New("invalid token")
	}
	c, e := NewClient(origin, token)
	if e != nil {
		return e
	}
	p, e := profilePath()
	if e != nil {
		return e
	}
	dir := filepath.Dir(p)
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".context-*")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	e = json.NewEncoder(f).Encode(loginContext{c.origin, token})
	if er := f.Close(); e == nil {
		e = er
	}
	if e != nil {
		return e
	}
	return os.Rename(tmp, p)
}
func Logout() error {
	p, e := profilePath()
	if e != nil {
		return e
	}
	e = os.Remove(p)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return fmt.Errorf("remove local context: %w", e)
	}
	return nil
}
