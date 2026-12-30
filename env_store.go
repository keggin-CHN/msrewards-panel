package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

var allowedConfigKeys = map[string]string{
	"MSR_TASK_SIGN":          "bool",
	"MSR_TASK_READ":          "bool",
	"MSR_TASK_PROMOS":        "bool",
	"MSR_TASK_QUIZ":          "bool",
	"MSR_TASK_SEARCH":        "bool",
	"MSR_TASK_EDGE":          "bool",
	"MSR_TASK_DESKTOPWEEKLY": "bool",
	"MSR_TASK_MONTHLY":       "bool",
	"MSR_TASK_CLAIMPOINTS":   "bool",
	"MSR_TASK_EXPLORE":       "bool",
	"MSR_REGION_CHECK":       "bool",
	"MSR_ENABLE_CDP":         "bool",
	"MSR_QL_NOTIFY":          "bool",
	"MSR_SPAN":               "int",
	"MSR_ROUND_MIN":          "int",
	"MSR_HOT_API":            "enum",
}

var allowedHotAPIs = map[string]bool{
	"offline":         true,
	"hot.nntool.cc":   true,
	"hot.baiwumm.com": true,
	"hot.cnxiaobai.com": true,
}

type SecretMeta struct {
	RefreshTokenExists bool     `json:"refreshTokenExists"`
	RefreshTokenLen    int      `json:"refreshTokenLen"`
	CookieExists       bool     `json:"cookieExists"`
	CookieLen          int      `json:"cookieLen"`
	CookieCount        int      `json:"cookieCount"`
	CookieNames        []string `json:"cookieNames"`
	HasU               bool     `json:"hasU"`
	HasMSAAuth         bool     `json:"hasMsaAuth"`
	HasAnon            bool     `json:"hasAnon"`
	HasWLS             bool     `json:"hasWls"`
	HasRnS             bool     `json:"hasRnS"`
}

type ConfigResponse struct {
	Values  map[string]string `json:"values"`
	Secrets SecretMeta        `json:"secrets"`
	EnvPath string            `json:"envPath"`
}

func readEnvRaw(envPath string) ([]string, map[string]string, error) {
	b, err := os.ReadFile(envPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, map[string]string{}, nil
		}
		return nil, nil, err
	}
	txt := strings.TrimPrefix(string(b), "\ufeff")
	txt = strings.ReplaceAll(txt, "\r\n", "\n")
	lines := strings.Split(txt, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	kv := make(map[string]string)
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		idx := strings.IndexByte(s, '=')
		if idx < 1 {
			continue
		}
		k := strings.TrimSpace(s[:idx])
		v := strings.TrimSpace(s[idx+1:])
		if len(v) > 1 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		kv[k] = v
	}
	return lines, kv, nil
}

func writeEnvUpdatesAtomic(envPath string, updates map[string]string) error {
	lines, _, err := readEnvRaw(envPath)
	if err != nil {
		return err
	}
	updated := make(map[string]bool, len(updates))
	out := make([]string, 0, len(lines)+len(updates))
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			out = append(out, line)
			continue
		}
		idx := strings.IndexByte(s, '=')
		if idx < 1 {
			out = append(out, line)
			continue
		}
		k := strings.TrimSpace(s[:idx])
		if val, ok := updates[k]; ok {
			out = append(out, k+"="+val)
			updated[k] = true
		} else {
			out = append(out, line)
		}
	}
	for k, val := range updates {
		if !updated[k] {
			out = append(out, k+"="+val)
		}
	}
	content := strings.Join(out, "\n") + "\n"
	dir := filepath.Dir(envPath)
	tmp, err := os.CreateTemp(dir, ".env.local.tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, envPath)
}

func parseCookieMeta(cookie string) SecretMeta {
	meta := SecretMeta{CookieNames: []string{}}
	c := strings.TrimSpace(cookie)
	if c == "" {
		return meta
	}
	meta.CookieExists = true
	meta.CookieLen = len(c)
	parts := strings.Split(c, ";")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		idx := strings.IndexByte(p, '=')
		if idx < 1 {
			continue
		}
		name := strings.TrimSpace(p[:idx])
		meta.CookieCount++
		meta.CookieNames = append(meta.CookieNames, name)
		switch name {
		case "_U":
			meta.HasU = true
		case ".MSA.Auth":
			meta.HasMSAAuth = true
		case "ANON":
			meta.HasAnon = true
		case "WLS":
			meta.HasWLS = true
		case "rn_S":
			meta.HasRnS = true
		}
	}
	return meta
}

func getConfigResponse(baseDir string) (ConfigResponse, error) {
	envPath := filepath.Join(baseDir, ".env.local")
	_, kv, err := readEnvRaw(envPath)
	if err != nil {
		return ConfigResponse{}, err
	}
	defaults := map[string]string{
		"MSR_TASK_SIGN":          "1",
		"MSR_TASK_READ":          "1",
		"MSR_TASK_PROMOS":        "1",
		"MSR_TASK_QUIZ":          "1",
		"MSR_TASK_SEARCH":        "1",
		"MSR_TASK_EDGE":          "1",
		"MSR_TASK_DESKTOPWEEKLY": "1",
		"MSR_TASK_MONTHLY":       "1",
		"MSR_TASK_CLAIMPOINTS":   "1",
		"MSR_TASK_EXPLORE":       "1",
		"MSR_REGION_CHECK":       "0",
		"MSR_ENABLE_CDP":         "0",
		"MSR_QL_NOTIFY":          "0",
		"MSR_SPAN":               "30",
		"MSR_ROUND_MIN":          "20",
		"MSR_HOT_API":            "offline",
	}
	vals := make(map[string]string, len(defaults))
	for k, def := range defaults {
		if v, ok := kv[k]; ok && v != "" {
			vals[k] = v
		} else {
			vals[k] = def
		}
	}
	sec := parseCookieMeta(kv["MSR_COOKIE"])
	rt := strings.TrimSpace(kv["MSR_REFRESH_TOKEN"])
	sec.RefreshTokenExists = rt != ""
	sec.RefreshTokenLen = len(rt)
	return ConfigResponse{
		Values:  vals,
		Secrets: sec,
		EnvPath: envPath,
	}, nil
}

func validateConfigUpdates(raw map[string]string) (map[string]string, error) {
	clean := make(map[string]string, len(raw))
	for k, v := range raw {
		kind, ok := allowedConfigKeys[k]
		if !ok {
			return nil, fmt.Errorf("不支持的配置项: %s", k)
		}
		v = strings.TrimSpace(v)
		switch kind {
		case "bool":
			if v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "on") {
				clean[k] = "1"
			} else if v == "0" || strings.EqualFold(v, "false") || strings.EqualFold(v, "off") {
				clean[k] = "0"
			} else {
				return nil, fmt.Errorf("%s 取值必须是 0 或 1", k)
			}
		case "int":
			var n int
			if _, err := fmt.Sscanf(v, "%d", &n); err != nil {
				return nil, fmt.Errorf("%s 必须是数字", k)
			}
			if k == "MSR_SPAN" && (n < 30 || n > 180) {
				return nil, errors.New("MSR_SPAN 必须在 30~180 秒之间")
			}
			if k == "MSR_ROUND_MIN" && (n < 5 || n > 60) {
				return nil, errors.New("MSR_ROUND_MIN 必须在 5~60 分钟之间")
			}
			clean[k] = fmt.Sprintf("%d", n)
		case "enum":
			if !allowedHotAPIs[v] {
				return nil, fmt.Errorf("MSR_HOT_API 不支持的值: %s", v)
			}
			clean[k] = v
		}
	}
	return clean, nil
}

type HARImportResult struct {
	OK          bool       `json:"ok"`
	SourceURL   string     `json:"sourceUrl"`
	Secrets     SecretMeta `json:"secrets"`
	Message     string     `json:"message"`
	EntryCount  int        `json:"entryCount"`
}

func extractCookieFromHAR(harBytes []byte) (string, string, int, error) {
	var doc struct {
		Log struct {
			Entries []struct {
				Request struct {
					URL     string `json:"url"`
					Method  string `json:"method"`
					Headers []struct {
						Name  string `json:"name"`
						Value string `json:"value"`
					} `json:"headers"`
					Cookies []struct {
						Name  string `json:"name"`
						Value string `json:"value"`
					} `json:"cookies"`
				} `json:"request"`
				Response struct {
					Status int `json:"status"`
				} `json:"response"`
			} `json:"entries"`
		} `json:"log"`
	}
	if err := json.Unmarshal(harBytes, &doc); err != nil {
		return "", "", 0, fmt.Errorf("HAR JSON 解析失败: %w", err)
	}
	if len(doc.Log.Entries) == 0 {
		return "", "", 0, errors.New("HAR 中没有任何请求记录")
	}

	bestScore := -1
	bestCookie := ""
	bestURL := ""

	for _, e := range doc.Log.Entries {
		u, err := url.Parse(e.Request.URL)
		if err != nil {
			continue
		}
		if !strings.EqualFold(u.Hostname(), "rewards.bing.com") {
			continue
		}

		// HTTP/2 exports split each cookie into its own cookie header row;
		// prefer request.cookies array when populated, otherwise join all cookie headers.
		var parts []string
		if len(e.Request.Cookies) > 0 {
			for _, c := range e.Request.Cookies {
				name := strings.TrimSpace(c.Name)
				if name != "" {
					parts = append(parts, name+"="+c.Value)
				}
			}
		} else {
			for _, h := range e.Request.Headers {
				if strings.EqualFold(h.Name, "cookie") {
					v := strings.Trim(strings.TrimSpace(h.Value), "; ")
					if v != "" {
						parts = append(parts, v)
					}
				}
			}
		}
		if len(parts) == 0 {
			continue
		}
		merged := strings.Join(parts, "; ")
		merged = strings.ReplaceAll(merged, "\r", "")
		merged = strings.ReplaceAll(merged, "\n", "")
		meta := parseCookieMeta(merged)

		score := meta.CookieCount
		if meta.HasU {
			score += 100
		}
		if meta.HasMSAAuth {
			score += 50
		}
		if meta.HasAnon {
			score += 20
		}
		if e.Response.Status == 200 {
			score += 10
		}
		if u.Path == "/earn" || u.Path == "/" || strings.HasPrefix(u.Path, "/dashboard") || strings.HasPrefix(u.Path, "/redeem") {
			score += 15
		}
		if score > bestScore {
			bestScore = score
			bestCookie = merged
			bestURL = u.Scheme + "://" + u.Host + u.Path
		}
	}

	if bestCookie == "" {
		return "", "", len(doc.Log.Entries), errors.New("未在 HAR 中找到 rewards.bing.com 的 Cookie（请确认是在已登录的 rewards.bing.com 刷新后导出的 HAR）")
	}
	return bestCookie, bestURL, len(doc.Log.Entries), nil
}
