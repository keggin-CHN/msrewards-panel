package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var (
	reSecretKV   = regexp.MustCompile(`(?i)\b(refresh_token|access_token|id_token|client_secret|cookie|password|token)=([^&\s;"']+)`)
	reBearer     = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._\-~+/=]{12,}`)
	reCookieHdr  = regexp.MustCompile(`(?im)^(\s*cookie\s*:\s*)(.+)$`)
)

func generateToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func redactSecrets(s string) string {
	s = reSecretKV.ReplaceAllStringFunc(s, func(m string) string {
		parts := strings.SplitN(m, "=", 2)
		if len(parts) != 2 {
			return m
		}
		k := strings.ToLower(parts[0])
		v := parts[1]
		// Only exempt known Chinese status tokens emitted by msrewards_ql.js self-check lines
		if (k == "refresh_token" || k == "cookie") && !strings.ContainsAny(v, ".;+/") {
			if v == "无" || strings.HasPrefix(v, "有") || strings.Contains(v, "项") || (k == "cookie" && isAllDigits(v)) {
				return m
			}
		}
		return parts[0] + "=[REDACTED]"
	})
	s = reBearer.ReplaceAllString(s, "Bearer [REDACTED]")
	s = reCookieHdr.ReplaceAllString(s, "${1}[REDACTED]")
	return s
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isAllowedHost(host, expectedPort string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	allowed := map[string]bool{
		"127.0.0.1:" + expectedPort: true,
		"localhost:" + expectedPort: true,
		"[::1]:" + expectedPort:     true,
		"127.0.0.1":                 true,
		"localhost":                 true,
	}
	return allowed[h]
}

func isAllowedOrigin(origin, expectedPort string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Scheme != "http" {
		return false
	}
	return isAllowedHost(u.Host, expectedPort)
}

func checkLoopback(w http.ResponseWriter, r *http.Request, port string) bool {
	if !isAllowedHost(r.Host, port) {
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "forbidden host"})
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && !isAllowedOrigin(origin, port) {
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "forbidden origin"})
		return false
	}
	return true
}

func checkCSRF(w http.ResponseWriter, r *http.Request, port, token string) bool {
	if !checkLoopback(w, r, port) {
		return false
	}
	got := strings.TrimSpace(r.Header.Get("X-Panel-Token"))
	if len(got) == 0 || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "invalid panel token"})
		return false
	}
	return true
}
