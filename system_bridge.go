package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	taskName       = "MicrosoftRewardsLocal"
	createNoWindow = 0x08000000
)

type TaskStatus struct {
	Exists          bool   `json:"exists"`
	State           string `json:"state"` // Ready, Running, Disabled, Unknown
	LastRunTime     string `json:"lastRunTime"`
	LastTaskResult  int64  `json:"lastTaskResult"`
	LastResultText  string `json:"lastResultText"`
	NextRunTime     string `json:"nextRunTime"`
	IntervalMinutes int    `json:"intervalMinutes"`
	HasLogonTrigger bool   `json:"hasLogonTrigger"`
	WorkingDir      string `json:"workingDir"`
}

type ProxifierStatus struct {
	Running         bool   `json:"running"`
	ProfileExists   bool   `json:"profileExists"`
	HasRewardsRule  bool   `json:"hasRewardsRule"`
	HasProbeRule    bool   `json:"hasProbeRule"`
	ProfilePath     string `json:"profilePath"`
	BackupExists    bool   `json:"backupExists"`
}

type CDPStatus struct {
	Online      bool     `json:"online"`
	Browser     string   `json:"browser"`
	Port        int      `json:"port"`
	BrowserPath string   `json:"browserPath"`
	StartURL    string   `json:"startUrl"`
	EarnTabOpen bool     `json:"earnTabOpen"`
	TabCount    int      `json:"tabCount"`
	Tabs        []string `json:"tabs"`
}

type HealthResponse struct {
	Task      TaskStatus      `json:"task"`
	Proxifier ProxifierStatus `json:"proxifier"`
	CDP       CDPStatus       `json:"cdp"`
	CheckedAt string          `json:"checkedAt"`
}

func runHiddenPowerShell(ctx context.Context, script string) (string, error) {
	return runHiddenPowerShellCtxEnv(ctx, script, nil)
}

func runHiddenPowerShellWithEnv(script string, extraEnv []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return runHiddenPowerShellCtxEnv(ctx, script, extraEnv)
}

func runHiddenPowerShellCtxEnv(ctx context.Context, script string, extraEnv []string) (string, error) {
	wrapped := "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; $OutputEncoding = [System.Text.Encoding]::UTF8; " + script
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", wrapped)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), errors.New(msg)
	}
	return stdout.String(), nil
}

func parseISOIntervalMin(iso string) int {
	if iso == "" {
		return 0
	}
	reH := regexp.MustCompile(`(\d+)H`)
	reM := regexp.MustCompile(`(\d+)M`)
	total := 0
	if m := reH.FindStringSubmatch(iso); m != nil {
		h, _ := strconv.Atoi(m[1])
		total += h * 60
	}
	if m := reM.FindStringSubmatch(iso); m != nil {
		mn, _ := strconv.Atoi(m[1])
		total += mn
	}
	return total
}

func describeTaskResult(code int64) string {
	switch code {
	case 0:
		return "正常完成"
	case 267009:
		return "正在运行"
	case 2147946720:
		return "上轮未结束，已跳过重叠触发"
	case 2147942667:
		return "目录不存在 (0x8007010B)"
	case 267011:
		return "尚未运行"
	default:
		return fmt.Sprintf("代码 %d (0x%X)", code, uint32(code))
	}
}

var (
	healthMu      sync.Mutex
	healthCached  HealthResponse
	healthCacheAt time.Time
)

func getHealth(baseDir string, force bool) HealthResponse {
	healthMu.Lock()
	if !force && time.Since(healthCacheAt) < 4*time.Second && healthCached.CheckedAt != "" {
		cp := healthCached
		healthMu.Unlock()
		return cp
	}
	healthMu.Unlock()

	var wg sync.WaitGroup
	var ts TaskStatus
	var ps ProxifierStatus
	var cs CDPStatus

	wg.Add(3)
	go func() { defer wg.Done(); ts = probeTask() }()
	go func() { defer wg.Done(); ps = probeProxifier() }()
	go func() { defer wg.Done(); cs = probeCDP(baseDir) }()
	wg.Wait()

	res := HealthResponse{
		Task:      ts,
		Proxifier: ps,
		CDP:       cs,
		CheckedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	healthMu.Lock()
	healthCached = res
	healthCacheAt = time.Now()
	healthMu.Unlock()
	return res
}

func invalidateHealthCache() {
	healthMu.Lock()
	healthCacheAt = time.Time{}
	healthMu.Unlock()
}

func probeTask() TaskStatus {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	ps := `
$t = Get-ScheduledTask -TaskName 'MicrosoftRewardsLocal' -ErrorAction SilentlyContinue
if (-not $t) { '{"exists":false}'; exit 0 }
$ti = Get-ScheduledTaskInfo -TaskName 'MicrosoftRewardsLocal' -ErrorAction SilentlyContinue
$rep = ($t.Triggers | Where-Object { $_.Repetition.Interval } | Select-Object -First 1).Repetition.Interval
$hasLogon = [bool]($t.Triggers | Where-Object { $_.CimClass.CimClassName -eq 'MSFT_TaskLogonTrigger' -and $_.Enabled })
$wd = ($t.Actions | Select-Object -First 1).WorkingDirectory
@{
  exists = $true
  state = $t.State.ToString()
  lastRunTime = if ($ti.LastRunTime) { $ti.LastRunTime.ToString('yyyy-MM-dd HH:mm:ss') } else { '' }
  lastTaskResult = [int64]$ti.LastTaskResult
  nextRunTime = if ($ti.NextRunTime) { $ti.NextRunTime.ToString('yyyy-MM-dd HH:mm:ss') } else { '' }
  repeat = [string]$rep
  hasLogonTrigger = $hasLogon
  workingDir = [string]$wd
} | ConvertTo-Json -Compress
`
	out, err := runHiddenPowerShell(ctx, ps)
	if err != nil {
		return TaskStatus{State: "Unknown", LastResultText: err.Error()}
	}
	out = strings.TrimSpace(out)
	var raw struct {
		Exists          bool   `json:"exists"`
		State           string `json:"state"`
		LastRunTime     string `json:"lastRunTime"`
		LastTaskResult  int64  `json:"lastTaskResult"`
		NextRunTime     string `json:"nextRunTime"`
		Repeat          string `json:"repeat"`
		HasLogonTrigger bool   `json:"hasLogonTrigger"`
		WorkingDir      string `json:"workingDir"`
	}
	if json.Unmarshal([]byte(out), &raw) != nil {
		return TaskStatus{State: "Unknown"}
	}
	return TaskStatus{
		Exists:          raw.Exists,
		State:           raw.State,
		LastRunTime:     raw.LastRunTime,
		LastTaskResult:  raw.LastTaskResult,
		LastResultText:  describeTaskResult(raw.LastTaskResult),
		NextRunTime:     raw.NextRunTime,
		IntervalMinutes: parseISOIntervalMin(raw.Repeat),
		HasLogonTrigger: raw.HasLogonTrigger,
		WorkingDir:      raw.WorkingDir,
	}
}

func probeProxifier() ProxifierStatus {
	appData := os.Getenv("APPDATA")
	profPath := filepath.Join(appData, "Proxifier4", "Profiles", "Default.ppx")
	bakPath := profPath + ".bak"
	ps := ProxifierStatus{ProfilePath: profPath}

	if b, err := os.ReadFile(profPath); err == nil {
		ps.ProfileExists = true
		s := string(b)
		ps.HasRewardsRule = strings.Contains(s, "Microsoft Rewards Direct") && strings.Contains(s, "prod.rewardsplatform.microsoft.com")
		ps.HasProbeRule = strings.Contains(s, "MSR Region Probe Direct") && strings.Contains(s, "disp-qryapi.3g.qq.com") && strings.Contains(s, "msrewards-panel.exe")
	}
	if _, err := os.Stat(bakPath); err == nil {
		ps.BackupExists = true
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := runHiddenPowerShell(ctx, "[bool](Get-Process Proxifier -ErrorAction SilentlyContinue)")
	if err == nil && strings.Contains(strings.ToLower(out), "true") {
		ps.Running = true
	}
	return ps
}

func probeCDP(baseDir string) CDPStatus {
	cfg := loadCDPConfig(baseDir)
	cs := CDPStatus{
		Tabs:        []string{},
		Port:        cfg.Port,
		BrowserPath: cfg.BrowserPath,
		StartURL:    cfg.StartURL,
	}
	client := &http.Client{Timeout: 1800 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/json/version", cfg.Port))
	if err != nil {
		return cs
	}
	defer resp.Body.Close()
	var ver struct {
		Browser string `json:"Browser"`
	}
	if json.NewDecoder(resp.Body).Decode(&ver) != nil || ver.Browser == "" {
		return cs
	}
	cs.Online = true
	cs.Browser = ver.Browser

	lresp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/json/list", cfg.Port))
	if err != nil {
		return cs
	}
	defer lresp.Body.Close()
	var list []struct {
		Type  string `json:"type"`
		URL   string `json:"url"`
		Title string `json:"title"`
	}
	if json.NewDecoder(lresp.Body).Decode(&list) == nil {
		for _, item := range list {
			if item.Type != "page" {
				continue
			}
			cs.TabCount++
			clean := strings.Split(item.URL, "?")[0]
			if len(cs.Tabs) < 6 {
				cs.Tabs = append(cs.Tabs, clean)
			}
			if strings.HasPrefix(item.URL, "https://rewards.bing.com/earn") {
				cs.EarnTabOpen = true
			}
		}
	}
	return cs
}

func actionRunNow() error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_, err := runHiddenPowerShell(ctx, "Start-ScheduledTask -TaskName 'MicrosoftRewardsLocal'")
	invalidateHealthCache()
	return err
}

func actionStop(baseDir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ps := `
Stop-ScheduledTask -TaskName 'MicrosoftRewardsLocal' -ErrorAction SilentlyContinue
Get-CimInstance Win32_Process -Filter "Name='node.exe'" | Where-Object { $_.CommandLine -like '*msrewards_ql.js*' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
`
	_, err := runHiddenPowerShell(ctx, ps)
	// Clear stale runLock safely (atomic write)
	statePath := filepath.Join(baseDir, ".ms_rewards_state.json")
	if b, e := os.ReadFile(statePath); e == nil {
		var m map[string]any
		if json.Unmarshal(b, &m) == nil {
			delete(m, "Config.runLock")
			delete(m, "Config.cronClaim")
			if out, e2 := json.MarshalIndent(m, "", "  "); e2 == nil {
				_ = writeFileAtomic(statePath, out)
			}
		}
	}
	invalidateHealthCache()
	return err
}

func actionToggleSchedule(enable bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := "Disable-ScheduledTask -TaskName 'MicrosoftRewardsLocal'"
	if enable {
		cmd = "Enable-ScheduledTask -TaskName 'MicrosoftRewardsLocal'"
	}
	_, err := runHiddenPowerShell(ctx, cmd)
	invalidateHealthCache()
	return err
}

func actionUpdateInterval(minutes int) error {
	allowed := map[int]bool{15: true, 30: true, 45: true, 60: true, 120: true}
	if !allowed[minutes] {
		return errors.New("仅支持 15 / 30 / 45 / 60 / 120 分钟")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ps := fmt.Sprintf(`
$t = Get-ScheduledTask -TaskName 'MicrosoftRewardsLocal'
$now = Get-Date
$m = %d
$next = $now.AddMinutes($m - ($now.Minute %% $m)).AddSeconds(-$now.Second)
$timeTrigger = New-ScheduledTaskTrigger -Once -At $next -RepetitionInterval (New-TimeSpan -Minutes $m)
$logonTrigger = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME
$logonTrigger.Delay = 'PT90S'
Set-ScheduledTask -TaskName 'MicrosoftRewardsLocal' -Trigger @($timeTrigger, $logonTrigger) | Out-Null
`, minutes)
	_, err := runHiddenPowerShell(ctx, ps)
	invalidateHealthCache()
	return err
}

func actionOpenCDPEdge(baseDir string) (string, error) {
	cfg := loadCDPConfig(baseDir)
	client := &http.Client{Timeout: 2500 * time.Millisecond}
	if resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/json/list", cfg.Port)); err == nil {
		var list []struct {
			ID   string `json:"id"`
			Type string `json:"type"`
			URL  string `json:"url"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&list)
		_ = resp.Body.Close()
		for _, item := range list {
			if item.Type == "page" && strings.HasPrefix(item.URL, cfg.StartURL) {
				_, _ = client.Get(fmt.Sprintf("http://127.0.0.1:%d/json/activate/%s", cfg.Port, item.ID))
				invalidateHealthCache()
				return fmt.Sprintf("已激活现有 CDP 浏览器窗口（127.0.0.1:%d）", cfg.Port), nil
			}
		}
		for _, item := range list {
			if item.Type == "page" && strings.HasPrefix(item.URL, "https://rewards.bing.com") {
				_, _ = client.Get(fmt.Sprintf("http://127.0.0.1:%d/json/activate/%s", cfg.Port, item.ID))
				invalidateHealthCache()
				return fmt.Sprintf("已激活现有 CDP 浏览器窗口（127.0.0.1:%d）", cfg.Port), nil
			}
		}
		if req, e := http.NewRequest("PUT", fmt.Sprintf("http://127.0.0.1:%d/json/new?%s", cfg.Port, url.QueryEscape(cfg.StartURL)), nil); e == nil {
			if nr, e2 := client.Do(req); e2 == nil {
				_ = nr.Body.Close()
				invalidateHealthCache()
				return fmt.Sprintf("已在现有 CDP 浏览器中打开 %s", cfg.StartURL), nil
			}
		}
	}

	if st, err := os.Stat(cfg.BrowserPath); err != nil || st.IsDir() {
		return "", fmt.Errorf("未找到配置的浏览器路径: %s", cfg.BrowserPath)
	}
	_ = os.MkdirAll(cfg.UserDataDir, 0755)
	cmdLine := fmt.Sprintf(`"%s" %s`, cfg.BrowserPath, buildCDPArgs(cfg))
	ps := `$r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $env:MSR_CDP_CMD }; $r.ReturnValue`
	out, err := runHiddenPowerShellWithEnv(ps, []string{"MSR_CDP_CMD=" + cmdLine})
	if err != nil {
		return "", err
	}
	invalidateHealthCache()
	if strings.TrimSpace(out) != "0" {
		return "", fmt.Errorf("启动失败，返回码: %s", strings.TrimSpace(out))
	}
	return fmt.Sprintf("已启动 %s（127.0.0.1:%d）", filepath.Base(cfg.BrowserPath), cfg.Port), nil
}

func actionCloseCDPBrowser(baseDir string) {
	cfg := loadCDPConfig(baseDir)
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	wsURL := ""
	if resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/json/version", cfg.Port)); err == nil {
		var ver struct {
			WS string `json:"webSocketDebuggerUrl"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&ver)
		_ = resp.Body.Close()
		wsURL = ver.WS
	}
	if wsURL != "" {
		if u, err := url.Parse(wsURL); err == nil && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") {
			if conn, err := net.DialTimeout("tcp", u.Host, 1200*time.Millisecond); err == nil {
				_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
				var keyBytes [16]byte
				_, _ = rand.Read(keyBytes[:])
				key := base64.StdEncoding.EncodeToString(keyBytes[:])
				req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", u.RequestURI(), u.Host, key)
				if _, err := conn.Write([]byte(req)); err == nil {
					br := bufio.NewReader(conn)
					statusLine, _ := br.ReadString('\n')
					if strings.Contains(statusLine, "101") {
						for {
							ln, err := br.ReadString('\n')
							if err != nil || ln == "\r\n" || ln == "\n" {
								break
							}
						}
						payload := []byte(`{"id":1,"method":"Browser.close"}`)
						var mask [4]byte
						_, _ = rand.Read(mask[:])
						frame := make([]byte, 0, 2+4+len(payload))
						frame = append(frame, 0x81, byte(0x80|len(payload)))
						frame = append(frame, mask[:]...)
						for i, b := range payload {
							frame = append(frame, b^mask[i%4])
						}
						_, _ = conn.Write(frame)
						var ack [128]byte
						_, _ = br.Read(ack[:])
					}
				}
				_ = conn.Close()
			}
		}
		// Give graceful Browser.close a brief window to finish flushing cookies
		for i := 0; i < 6; i++ {
			time.Sleep(250 * time.Millisecond)
			if r, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/json/version", cfg.Port)); err != nil {
				return
			} else {
				_ = r.Body.Close()
			}
		}
	}
	// Scoped fallback: only target processes matching BOTH this CDP port AND user-data-dir
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ps := `
$portArg = "--remote-debugging-port=" + $env:MSR_CDP_PORT
$dirVal = $env:MSR_CDP_DIR.ToLower()
Get-CimInstance Win32_Process | Where-Object {
  $_.CommandLine -and $_.CommandLine.Contains($portArg) -and $_.CommandLine.ToLower().Contains($dirVal)
} | ForEach-Object {
  $proc = Get-Process -Id $_.ProcessId -ErrorAction SilentlyContinue
  if ($proc) {
    [void]$proc.CloseMainWindow()
  }
}
`
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	cmd.Env = append(os.Environ(), fmt.Sprintf("MSR_CDP_PORT=%d", cfg.Port), "MSR_CDP_DIR="+cfg.UserDataDir)
	_ = cmd.Run()
}

func actionExitAll(baseDir string) bool {
	ts := probeTask()
	pausedByExit := ts.Exists && !strings.EqualFold(ts.State, "Disabled")
	_ = actionStop(baseDir)
	if pausedByExit {
		_ = actionToggleSchedule(false)
	}
	actionCloseCDPBrowser(baseDir)
	invalidateHealthCache()
	return pausedByExit
}

func actionSelfCheck(baseDir string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "msrewards_ql.js")
	cmd.Dir = baseDir
	cmd.Env = append(os.Environ(), "MSR_CHECK=1", "NODE_OPTIONS=--dns-result-order=ipv4first")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return redactSecrets(out.String()), err
}

type ProbeResult struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"` // region, latency
	Family string `json:"family,omitempty"`
	OK     bool   `json:"ok"`
	Status int    `json:"status"`
	Ms     int64  `json:"ms"`
	Value  string `json:"value"`
}

func newFamilyClient(network string, timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func runNetworkDiagnostics() []ProbeResult {
	results := make([]ProbeResult, 9)
	var wg sync.WaitGroup

	doProbe := func(idx int, name, kind, network, family, targetURL string, headers map[string]string, parse func(int, string, http.Header) (bool, string)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t0 := time.Now()
			client := newFamilyClient(network, 8*time.Second)
			req, _ := http.NewRequest("GET", targetURL, nil)
			req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36 Edg/144.0.0.0")
			for k, v := range headers {
				req.Header.Set(k, v)
			}
			resp, err := client.Do(req)
			ms := time.Since(t0).Milliseconds()
			if err != nil {
				results[idx] = ProbeResult{Name: name, Kind: kind, Family: family, OK: false, Ms: ms, Value: err.Error()}
				return
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
			ok, val := parse(resp.StatusCode, string(body), resp.Header)
			results[idx] = ProbeResult{Name: name, Kind: kind, Family: family, OK: ok, Status: resp.StatusCode, Ms: ms, Value: val}
		}()
	}

	reCC := regexp.MustCompile(`RevIpCC:"([A-Za-z]{2})"`)
	reReg := regexp.MustCompile(`Region:"([A-Za-z]{2})"`)
	reLoc := regexp.MustCompile(`(?m)^loc=(.+)$`)

	doProbe(0, "bing", "region", "tcp4", "IPv4", "https://www.bing.com/?_="+strconv.FormatInt(time.Now().UnixMilli(), 10),
		map[string]string{"accept-language": "zh-CN,zh;q=0.9", "cache-control": "no-cache"},
		func(st int, body string, h http.Header) (bool, string) {
			flat := strings.ReplaceAll(body, " ", "")
			if m := reCC.FindStringSubmatch(flat); m != nil {
				cc := strings.ToUpper(m[1])
				return cc == "CN", cc
			}
			if m := reReg.FindStringSubmatch(flat); m != nil {
				cc := strings.ToUpper(m[1])
				return cc == "CN", cc
			}
			if strings.Contains(body, "cn.bing.com") || strings.Contains(h.Get("Location"), "cn.bing.com") {
				return true, "CN"
			}
			return false, fmt.Sprintf("HTTP %d", st)
		})

	doProbe(1, "cloudflare", "region", "tcp4", "IPv4", "https://www.cloudflare.com/cdn-cgi/trace", nil,
		func(st int, body string, _ http.Header) (bool, string) {
			if m := reLoc.FindStringSubmatch(body); m != nil {
				cc := strings.TrimSpace(strings.ToUpper(m[1]))
				return cc == "CN", cc
			}
			return false, fmt.Sprintf("HTTP %d", st)
		})

	doProbe(2, "ipinfo", "region", "tcp4", "IPv4", "https://ipinfo.io/json", nil,
		func(st int, body string, _ http.Header) (bool, string) {
			var d struct {
				Country string `json:"country"`
			}
			if json.Unmarshal([]byte(body), &d) == nil && d.Country != "" {
				cc := strings.ToUpper(d.Country)
				return cc == "CN", cc
			}
			return false, fmt.Sprintf("HTTP %d", st)
		})

	doProbe(3, "ip.sb", "region", "tcp4", "IPv4", "https://api.ip.sb/geoip", nil,
		func(st int, body string, _ http.Header) (bool, string) {
			var d struct {
				CC string `json:"country_code"`
			}
			if json.Unmarshal([]byte(body), &d) == nil && d.CC != "" {
				cc := strings.ToUpper(d.CC)
				return cc == "CN", cc
			}
			return false, fmt.Sprintf("HTTP %d", st)
		})

	doProbe(4, "tencent", "region", "tcp4", "IPv4", "https://disp-qryapi.3g.qq.com/v1/dispatch",
		map[string]string{"referer": "https://3g.qq.com/"},
		func(st int, body string, _ http.Header) (bool, string) {
			var d struct {
				Code   int    `json:"code"`
				IPInfo string `json:"ipInfo"`
			}
			if json.Unmarshal([]byte(body), &d) == nil && d.Code == 0 {
				txt := strings.TrimSpace(strings.NewReplacer("#", " ", "*", " ").Replace(d.IPInfo))
				return strings.Contains(txt, "中国"), txt
			}
			return false, fmt.Sprintf("HTTP %d", st)
		})

	simpleLat := func(st int, _ string, _ http.Header) (bool, string) {
		return st > 0 && st < 500, fmt.Sprintf("HTTP %d", st)
	}
	doProbe(5, "rewards.bing.com/earn", "latency", "tcp4", "IPv4", "https://rewards.bing.com/earn", nil, simpleLat)
	doProbe(6, "rewards.bing.com/earn", "latency", "tcp6", "IPv6", "https://rewards.bing.com/earn", nil, simpleLat)
	doProbe(7, "prod.rewardsplatform", "latency", "tcp4", "IPv4", "https://prod.rewardsplatform.microsoft.com/", nil, simpleLat)
	doProbe(8, "prod.rewardsplatform", "latency", "tcp6", "IPv6", "https://prod.rewardsplatform.microsoft.com/", nil, simpleLat)

	wg.Wait()
	return results
}

func openBrowser(u string) {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	_ = cmd.Start()
}
