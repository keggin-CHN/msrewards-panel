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

type CDPBrowserConfig struct {
	BrowserPath string `json:"browserPath"`
	UserDataDir string `json:"userDataDir"`
	Port        int    `json:"port"`
	StartURL    string `json:"startUrl"`
	ExtraArgs   string `json:"extraArgs"`
}

type BrowserCandidate struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func defaultCDPConfig() CDPBrowserConfig {
	localApp := os.Getenv("LOCALAPPDATA")
	return CDPBrowserConfig{
		BrowserPath: detectFirstBrowser(),
		UserDataDir: filepath.Join(localApp, "Microsoft", "Edge", "CDPUserData"),
		Port:        9224,
		StartURL:    "https://rewards.bing.com/earn",
		ExtraArgs:   "",
	}
}

func detectInstalledBrowsers() []BrowserCandidate {
	candidates := []struct {
		name string
		path string
	}{
		{"Microsoft Edge (x86)", `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`},
		{"Microsoft Edge", `C:\Program Files\Microsoft\Edge\Application\msedge.exe`},
		{"Google Chrome", `C:\Program Files\Google\Chrome\Application\chrome.exe`},
		{"Google Chrome (x86)", `C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`},
		{"Brave Browser", `C:\Program Files\BraveSoftware\Brave-Browser\Application\brave.exe`},
		{"Vivaldi", filepath.Join(os.Getenv("LOCALAPPDATA"), `Vivaldi\Application\vivaldi.exe`)},
	}
	var out []BrowserCandidate
	for _, c := range candidates {
		if st, err := os.Stat(c.path); err == nil && !st.IsDir() {
			out = append(out, BrowserCandidate{Name: c.name, Path: c.path})
		}
	}
	return out
}

func detectFirstBrowser() string {
	list := detectInstalledBrowsers()
	if len(list) > 0 {
		return list[0].Path
	}
	return `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`
}

func panelConfigPath(baseDir string) string {
	return filepath.Join(baseDir, "panel", "panel-config.json")
}

func loadCDPConfig(baseDir string) CDPBrowserConfig {
	cfg := defaultCDPConfig()
	b, err := os.ReadFile(panelConfigPath(baseDir))
	if err != nil {
		return cfg
	}
	var saved CDPBrowserConfig
	if json.Unmarshal(b, &saved) != nil {
		return cfg
	}
	if strings.TrimSpace(saved.BrowserPath) != "" {
		cfg.BrowserPath = strings.TrimSpace(saved.BrowserPath)
	}
	if strings.TrimSpace(saved.UserDataDir) != "" {
		cfg.UserDataDir = strings.TrimSpace(saved.UserDataDir)
	}
	if saved.Port >= 1024 && saved.Port <= 65535 {
		cfg.Port = saved.Port
	}
	if strings.TrimSpace(saved.StartURL) != "" {
		cfg.StartURL = strings.TrimSpace(saved.StartURL)
	}
	cfg.ExtraArgs = strings.TrimSpace(saved.ExtraArgs)
	return cfg
}

func validateCDPConfig(c *CDPBrowserConfig) error {
	c.BrowserPath = strings.Trim(strings.TrimSpace(c.BrowserPath), `"`)
	c.UserDataDir = strings.Trim(strings.TrimSpace(c.UserDataDir), `"`)
	c.StartURL = strings.TrimSpace(c.StartURL)
	c.ExtraArgs = strings.TrimSpace(c.ExtraArgs)

	if c.BrowserPath == "" {
		return errors.New("浏览器可执行文件路径不能为空")
	}
	if !strings.EqualFold(filepath.Ext(c.BrowserPath), ".exe") {
		return errors.New("浏览器路径必须指向 .exe 可执行文件")
	}
	st, err := os.Stat(c.BrowserPath)
	if err != nil || st.IsDir() {
		return fmt.Errorf("未找到浏览器文件: %s", c.BrowserPath)
	}
	if c.UserDataDir == "" {
		return errors.New("用户数据目录不能为空")
	}
	if strings.ContainsAny(c.UserDataDir, "\r\n\"'") {
		return errors.New("用户数据目录包含非法字符")
	}
	if c.Port < 1024 || c.Port > 65535 {
		return errors.New("CDP 端口必须在 1024~65535 之间")
	}
	if c.StartURL == "" {
		c.StartURL = "https://rewards.bing.com/earn"
	}
	u, err := url.Parse(c.StartURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("启动页 URL 必须是合法的 http:// 或 https:// 地址")
	}
	if strings.ContainsAny(c.ExtraArgs, "\r\n") {
		return errors.New("附加参数不能包含换行符")
	}
	return nil
}

func saveCDPConfig(baseDir string, c CDPBrowserConfig) error {
	if err := validateCDPConfig(&c); err != nil {
		return err
	}
	p := panelConfigPath(baseDir)
	_ = os.MkdirAll(filepath.Dir(p), 0755)
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), "panel-config.tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, p); err != nil {
		return err
	}

	// Sync port into .env.local so msrewards_ql.js picks it up
	envPath := filepath.Join(baseDir, ".env.local")
	if err := writeEnvUpdatesAtomic(envPath, map[string]string{"MSR_CDP_PORT": fmt.Sprintf("%d", c.Port)}); err != nil {
		return err
	}

	// Sync Config.cdpPort atomically into .ms_rewards_state.json if present
	statePath := filepath.Join(baseDir, ".ms_rewards_state.json")
	if sb, err := os.ReadFile(statePath); err == nil {
		var m map[string]any
		if json.Unmarshal(sb, &m) == nil {
			m["Config.cdpPort"] = c.Port
			if out, err2 := json.MarshalIndent(m, "", "  "); err2 == nil {
				_ = writeFileAtomic(statePath, out)
			}
		}
	}
	return nil
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, path)
}

func buildCDPArgs(c CDPBrowserConfig) string {
	args := fmt.Sprintf(`--remote-debugging-address=127.0.0.1 --remote-debugging-port=%d --user-data-dir="%s"`, c.Port, c.UserDataDir)
	if c.ExtraArgs != "" {
		args += " " + c.ExtraArgs
	}
	args += " " + c.StartURL
	return args
}

func updateCDPShortcuts(c CDPBrowserConfig) error {
	args := buildCDPArgs(c)
	// Pass values via env vars to avoid PowerShell quoting issues
	ps := `
$sh = New-Object -ComObject WScript.Shell
$desk = Join-Path ([Environment]::GetFolderPath('Desktop')) 'Rewards Edge.lnk'
$start = Join-Path ([Environment]::GetFolderPath('Startup')) 'Rewards Edge.lnk'
foreach ($p in @($desk, $start)) {
    $lnk = $sh.CreateShortcut($p)
    $lnk.TargetPath = $env:MSR_SH_EXE
    $lnk.Arguments = $env:MSR_SH_ARGS
    $lnk.WorkingDirectory = Split-Path -Parent $env:MSR_SH_EXE
    $lnk.Description = "Dedicated browser for Microsoft Rewards CDP (127.0.0.1:$($env:MSR_SH_PORT))"
    $lnk.Save()
}
`
	env := []string{
		"MSR_SH_EXE=" + c.BrowserPath,
		"MSR_SH_ARGS=" + args,
		fmt.Sprintf("MSR_SH_PORT=%d", c.Port),
	}
	_, err := runHiddenPowerShellWithEnv(ps, env)
	return err
}
