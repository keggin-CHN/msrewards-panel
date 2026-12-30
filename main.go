package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed public/*
var embeddedPublic embed.FS

type App struct {
	baseDir string
	addr    string
	port    string
	token   string
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (a *App) handleOverview(w http.ResponseWriter, r *http.Request) {
	if !checkLoopback(w, r, a.port) {
		return
	}
	runs := loadAllRuns(a.baseDir)
	_, daily := buildSeriesAndDaily(runs, "7d")
	health := getHealth(a.baseDir, false)
	state := readSafeState(a.baseDir)
	cfg, _ := getConfigResponse(a.baseDir)

	var latest *RunRecord
	if len(runs) > 0 {
		cp := runs[len(runs)-1]
		latest = &cp
	}

	latestPts := 0
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].InitialPoints > 0 {
			latestPts = runs[i].InitialPoints
			break
		}
	}

	today := time.Now().Format("2006-01-02")
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	var todayStat, yestStat *DailyStat
	for i := range daily {
		if daily[i].Date == today {
			cp := daily[i]
			todayStat = &cp
		} else if daily[i].Date == yesterday {
			cp := daily[i]
			yestStat = &cp
		}
	}

	// Best current progress merging latest run + state snapshot
	streakDays := 0
	readDone, readMax := 0, 30
	searchDone, searchMax := 0, 120
	edgeDone, edgeMax := 0, 6
	monthlyDone, monthlyMax := 0, 0
	monthlyStatus := ""
	dailySetDone := 0
	signOK, readOK, searchOK, edgeOK, dailySetOK, promosOK := false, false, false, false, false, false
	desktopOK, exploreOK := false, false
	exploreDone, exploreMax, exploreLocked := 0, 4, 0
	desktopStatus, exploreStatus, claimStatus := "", "", ""
	claimOK, claimPoints := false, 0
	goalsDone, goalsTotal := 0, 6
	var regionOK *bool
	regionDetail := ""

	todayRuns := 0
	for _, run := range runs {
		if run.Date == today {
			todayRuns++
			if run.StreakDays > streakDays {
				streakDays = run.StreakDays
			}
			if run.ReadDone >= readDone {
				readDone, readMax = run.ReadDone, run.ReadMax
			}
			if run.ReadOK {
				readOK = true
			}
			if run.SearchDone >= searchDone {
				searchDone, searchMax = run.SearchDone, run.SearchMax
			}
			if run.SearchOK {
				searchOK = true
			}
			if run.EdgeDone >= edgeDone {
				edgeDone, edgeMax = run.EdgeDone, run.EdgeMax
			}
			if run.EdgeOK {
				edgeOK = true
			}
			if run.SignOK {
				signOK = true
			}
			if run.DailySetOK {
				dailySetOK = true
			}
			if run.DailySetDone > dailySetDone {
				dailySetDone = run.DailySetDone
			}
			if run.PromosOK {
				promosOK = true
			}
			if run.MonthlyMax > 0 && run.MonthlyDone >= monthlyDone {
				monthlyDone, monthlyMax = run.MonthlyDone, run.MonthlyMax
			}
			if run.MonthlyStatus != "" {
				monthlyStatus = run.MonthlyStatus
			}
			if run.DesktopStatus != "" {
				desktopStatus = run.DesktopStatus
			}
			if run.DesktopOK {
				desktopOK = true
			}
			if run.ExploreMax > 0 {
				exploreDone, exploreMax, exploreLocked = run.ExploreDone, run.ExploreMax, run.ExploreLocked
			}
			if run.ExploreStatus != "" {
				exploreStatus = run.ExploreStatus
			}
			if run.ExploreOK {
				exploreOK = true
			}
			if run.ClaimStatus != "" {
				claimStatus = run.ClaimStatus
			}
			if run.ClaimOK {
				claimOK = true
				if run.ClaimPoints > claimPoints {
					claimPoints = run.ClaimPoints
				}
			}
			if run.GoalsDone > goalsDone {
				goalsDone = run.GoalsDone
				if run.GoalsTotal > 0 {
					goalsTotal = run.GoalsTotal
				}
			}
			if run.RegionOK != nil {
				v := *run.RegionOK
				regionOK = &v
				regionDetail = run.RegionDetail
			}
		}
	}
	if streakDays == 0 && latest != nil {
		streakDays = latest.StreakDays
	}

	// Enrich from state.json for today; prefer live Config.edge over max(run.EdgeDone)
	// because EdgeStreak resets to 0/6 when retrying an unconfirmed cycle.
	todayInt, _ := strconv.Atoi(time.Now().Format("20060102"))
	if edgeObj, ok := state.Data["Config.edge"].(map[string]any); ok {
		if int(toFloat(edgeObj["date"])) == todayInt {
			edgeDone = int(toFloat(edgeObj["count"]))
			if tot := int(toFloat(edgeObj["total"])); tot > 0 {
				edgeMax = tot
			}
			comp, _ := edgeObj["complete"].(bool)
			edgeOK = comp || (edgeMax > 0 && edgeDone >= edgeMax)
		}
	}
	if msObj, ok := state.Data["Config.monthlyState"].(map[string]any); ok {
		if qs, ok := msObj["quests"].(map[string]any); ok {
			dSum, tSum := 0, 0
			for _, qv := range qs {
				if qm, ok := qv.(map[string]any); ok {
					dSum += int(toFloat(qm["done"]))
					tSum += int(toFloat(qm["total"]))
				}
			}
			if tSum > 0 {
				monthlyDone, monthlyMax = dSum, tSum
			}
		}
	}
	if dsDate := int(toFloat(state.Data["Config.dailySetDoneDate"])); dsDate == todayInt {
		dailySetOK = true
	}
	if dsArr, ok := state.Data["Config.dailySetProcessed"].([]any); ok {
		cnt := 0
		for _, item := range dsArr {
			if im, ok := item.(map[string]any); ok && int(toFloat(im["date"])) == todayInt && im["ok"] == true {
				cnt++
			}
		}
		if cnt > dailySetDone {
			dailySetDone = cnt
		}
	}

	todayEarned := 0
	if todayStat != nil {
		todayEarned = todayStat.DeltaPoints
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"now":            time.Now().Format("2006-01-02 15:04:05"),
		"points":         latestPts,
		"todayEarned":    todayEarned,
		"yesterdayDelta": func() int { if yestStat != nil { return yestStat.DeltaPoints }; return 0 }(),
		"streakDays":     streakDays,
		"todayRuns":      todayRuns,
		"totalRuns":      len(runs),
		"goalsDone":      goalsDone,
		"goalsTotal":     goalsTotal,
		"regionOk":       regionOK,
		"regionDetail":   regionDetail,
		"tasks": map[string]any{
			"signOk":        signOK,
			"signPoint":     int(toFloat(state.Data["Config.signPoint"])),
			"readDone":      readDone,
			"readMax":       readMax,
			"readOk":        readOK,
			"searchDone":    searchDone,
			"searchMax":     searchMax,
			"searchOk":      searchOK,
			"edgeDone":      edgeDone,
			"edgeMax":       edgeMax,
			"edgeOk":        edgeOK,
			"dailySetDone":  dailySetDone,
			"dailySetOk":    dailySetOK,
			"promosOk":      promosOK,
			"monthlyDone":   monthlyDone,
			"monthlyMax":    monthlyMax,
			"monthlyStatus": monthlyStatus,
			"desktopOk":     desktopOK,
			"desktopStatus": desktopStatus,
			"exploreDone":   exploreDone,
			"exploreMax":    exploreMax,
			"exploreLocked": exploreLocked,
			"exploreOk":     exploreOK,
			"exploreStatus": exploreStatus,
			"claimStatus":   claimStatus,
			"claimOk":       claimOK,
			"claimPoints":   claimPoints,
		},
		"latestRun": latest,
		"health":    health,
		"secrets":   cfg.Secrets,
		"dpl":       state.Data["Config.dpl"],
		"stateAt":   state.UpdatedAt,
	})
}

func toFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	default:
		return 0
	}
}

func (a *App) handleRuns(w http.ResponseWriter, r *http.Request) {
	if !checkLoopback(w, r, a.port) {
		return
	}
	runs := loadAllRuns(a.baseDir)
	dateFilter := strings.TrimSpace(r.URL.Query().Get("date"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 80
	}
	// Reverse chronological order
	var out []RunRecord
	for i := len(runs) - 1; i >= 0; i-- {
		if dateFilter != "" && runs[i].Date != dateFilter {
			continue
		}
		out = append(out, runs[i])
		if len(out) >= limit {
			break
		}
	}
	if out == nil {
		out = []RunRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runs": out, "total": len(runs)})
}

func (a *App) handleRunLog(w http.ResponseWriter, r *http.Request) {
	if !checkLoopback(w, r, a.port) {
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/runs/")
	if !strings.HasSuffix(path, "/log") {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
		return
	}
	id := strings.TrimSuffix(path, "/log")
	level := r.URL.Query().Get("level")
	q := r.URL.Query().Get("q")
	run, lines, err := loadRunLog(a.baseDir, id, level, q)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "未找到该轮日志"})
		return
	}
	if r.URL.Query().Get("download") == "1" {
		var sb strings.Builder
		for _, ln := range lines {
			sb.WriteString(ln.Text)
			sb.WriteByte('\n')
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="msrewards-%s.log"`, id))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(sb.String()))
		return
	}
	if lines == nil {
		lines = []LogLine{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "run": run, "lines": lines})
}

func (a *App) handleSeries(w http.ResponseWriter, r *http.Request) {
	if !checkLoopback(w, r, a.port) {
		return
	}
	rng := r.URL.Query().Get("range")
	if rng == "" {
		rng = "7d"
	}
	runs := loadAllRuns(a.baseDir)
	pts, daily := buildSeriesAndDaily(runs, rng)
	if pts == nil {
		pts = []SeriesPoint{}
	}
	if daily == nil {
		daily = []DailyStat{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "range": rng, "points": pts, "daily": daily})
}

func (a *App) handleState(w http.ResponseWriter, r *http.Request) {
	if !checkLoopback(w, r, a.port) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "state": readSafeState(a.baseDir)})
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !checkLoopback(w, r, a.port) {
		return
	}
	force := r.URL.Query().Get("force") == "1"
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "health": getHealth(a.baseDir, force)})
}

func (a *App) handleConfigGet(w http.ResponseWriter, r *http.Request) {
	if !checkLoopback(w, r, a.port) {
		return
	}
	cfg, err := getConfigResponse(a.baseDir)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": cfg})
}

func (a *App) handleConfigPost(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r, a.port, a.token) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	var body struct {
		Values map[string]string `json:"values"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式错误"})
		return
	}
	clean, err := validateConfigUpdates(body.Values)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	envPath := filepath.Join(a.baseDir, ".env.local")
	if err := writeEnvUpdatesAtomic(envPath, clean); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	cfg, _ := getConfigResponse(a.baseDir)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "配置已保存，下轮任务生效", "config": cfg})
}

func (a *App) handleSecretsPost(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r, a.port, a.token) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256*1024)
	var body struct {
		RefreshToken string `json:"refreshToken"`
		Cookie       string `json:"cookie"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式错误"})
		return
	}
	updates := map[string]string{}
	if rt := strings.TrimSpace(body.RefreshToken); rt != "" {
		rt = strings.ReplaceAll(strings.ReplaceAll(rt, "\r", ""), "\n", "")
		if strings.HasPrefix(strings.ToUpper(rt), "MSR_REFRESH_TOKEN=") {
			rt = strings.TrimSpace(rt[len("MSR_REFRESH_TOKEN="):])
		}
		rt = strings.Trim(rt, `"'`)
		if rt != "" {
			updates["MSR_REFRESH_TOKEN"] = rt
		}
	}
	if ck := strings.TrimSpace(body.Cookie); ck != "" {
		ck = strings.ReplaceAll(strings.ReplaceAll(ck, "\r", ""), "\n", "")
		if strings.HasPrefix(strings.ToUpper(ck), "MSR_COOKIE=") {
			ck = strings.TrimSpace(ck[len("MSR_COOKIE="):])
		} else if strings.HasPrefix(strings.ToLower(ck), "cookie:") {
			ck = strings.TrimSpace(ck[len("cookie:"):])
		}
		ck = strings.Trim(ck, `"'`)
		if ck != "" {
			updates["MSR_COOKIE"] = ck
		}
	}
	if len(updates) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "未提供需要更新的凭据"})
		return
	}
	envPath := filepath.Join(a.baseDir, ".env.local")
	if err := writeEnvUpdatesAtomic(envPath, updates); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	cfg, _ := getConfigResponse(a.baseDir)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "凭据已原子写入 .env.local（不回显内容）",
		"secrets": cfg.Secrets,
	})
}

func (a *App) handleImportHAR(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r, a.port, a.token) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 30*1024*1024)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "读取 HAR 失败（上限 30 MB）"})
		return
	}
	cookie, srcURL, entryCount, err := extractCookieFromHAR(data)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	envPath := filepath.Join(a.baseDir, ".env.local")
	if err := writeEnvUpdatesAtomic(envPath, map[string]string{"MSR_COOKIE": cookie}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	meta := parseCookieMeta(cookie)
	msg := fmt.Sprintf("已从 %s 提取并写入 %d 项 Cookie（%d 字符，未落盘保存 HAR）", srcURL, meta.CookieCount, meta.CookieLen)
	writeJSON(w, http.StatusOK, HARImportResult{
		OK:         true,
		SourceURL:  srcURL,
		Secrets:    meta,
		Message:    msg,
		EntryCount: entryCount,
	})
}

func (a *App) handleLogStream(w http.ResponseWriter, r *http.Request) {
	if !checkLoopback(w, r, a.port) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	logPath := filepath.Join(a.baseDir, "msrewards_local.log")
	initLines, offset := readTailLines(logPath, 220)
	if initBytes, err := json.Marshal(initLines); err == nil {
		_, _ = fmt.Fprintf(w, "event: init\ndata: %s\n\n", initBytes)
		flusher.Flush()
	}

	lineIdx := 0
	if len(initLines) > 0 {
		lineIdx = initLines[len(initLines)-1].Index
	}

	ticker := time.NewTicker(800 * time.Millisecond)
	keepalive := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case <-ticker.C:
			info, err := os.Stat(logPath)
			if err != nil {
				continue
			}
			if info.Size() < offset {
				// Rotated or truncated
				offset = 0
				lineIdx = 0
				_, _ = fmt.Fprint(w, "event: reset\ndata: {}\n\n")
				flusher.Flush()
			}
			if info.Size() == offset {
				continue
			}
			f, err := os.Open(logPath)
			if err != nil {
				continue
			}
			_, _ = f.Seek(offset, io.SeekStart)
			buf, _ := io.ReadAll(f)
			_ = f.Close()
			if len(buf) == 0 {
				continue
			}
			// Only process complete newline-terminated byte slices so CRLF/UTF-8 offsets stay exact
			lastNL := bytes.LastIndexByte(buf, '\n')
			if lastNL < 0 {
				continue
			}
			complete := buf[:lastNL+1]
			offset += int64(len(complete))
			chunk := strings.ReplaceAll(string(complete), "\r\n", "\n")
			rawLines := strings.Split(chunk, "\n")
			if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
				rawLines = rawLines[:len(rawLines)-1]
			}
			var batch []LogLine
			for _, s := range rawLines {
				lineIdx++
				if s == "" {
					continue
				}
				safe := redactSecrets(s)
				batch = append(batch, LogLine{
					Index: lineIdx,
					Text:  safe,
					Level: classifyLogLine(safe),
				})
			}
			if len(batch) > 0 {
				if b, err := json.Marshal(batch); err == nil {
					_, _ = fmt.Fprintf(w, "event: lines\ndata: %s\n\n", b)
					flusher.Flush()
				}
			}
		}
	}
}

func (a *App) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	if !checkCSRF(w, r, a.port, a.token) {
		return
	}
	action := strings.TrimPrefix(r.URL.Path, "/api/actions/")
	switch action {
	case "run-now":
		if err := actionRunNow(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已触发 MicrosoftRewardsLocal 运行"})
	case "stop":
		if err := actionStop(a.baseDir); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已停止当前任务并清理陈旧运行锁"})
	case "toggle-schedule":
		var body struct {
			Enable bool `json:"enable"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式错误"})
			return
		}
		if err := actionToggleSchedule(body.Enable); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		msg := "计划任务已暂停"
		if body.Enable {
			msg = "计划任务已恢复启用"
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
	case "update-interval":
		var body struct {
			Minutes int `json:"minutes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式错误"})
			return
		}
		if err := actionUpdateInterval(body.Minutes); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": fmt.Sprintf("已更新为每 %d 分钟运行一次（保留开机 90s 触发）", body.Minutes)})
	case "open-cdp-edge":
		msg, err := actionOpenCDPEdge(a.baseDir)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
	case "self-check":
		out, err := actionSelfCheck(a.baseDir)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "output": out, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": out, "message": "自检完成"})
	case "diagnose-net":
		results := runNetworkDiagnostics()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results, "health": getHealth(a.baseDir, true)})
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "未知操作"})
	}
}

func (a *App) handleDiagnosticExport(w http.ResponseWriter, r *http.Request) {
	if !checkLoopback(w, r, a.port) {
		return
	}
	runs := loadAllRuns(a.baseDir)
	var latest *RunRecord
	if len(runs) > 0 {
		cp := runs[len(runs)-1]
		latest = &cp
	}
	cfg, _ := getConfigResponse(a.baseDir)
	report := map[string]any{
		"exportedAt": time.Now().Format("2006-01-02 15:04:05"),
		"health":     getHealth(a.baseDir, true),
		"config":     cfg,
		"state":      readSafeState(a.baseDir),
		"latestRun":  latest,
	}
	b, _ := json.MarshalIndent(report, "", "  ")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="msrewards-diag-%s.json"`, time.Now().Format("20060102-150405")))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (a *App) handleTaskDetail(w http.ResponseWriter, r *http.Request) {
	if !checkLoopback(w, r, a.port) {
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/tasks/")
	if !strings.HasSuffix(path, "/detail") {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
		return
	}
	key := strings.TrimSuffix(path, "/detail")
	detail, ok := buildTaskDetail(a.baseDir, key)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "未知任务类型"})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (a *App) handleCDPConfigGet(w http.ResponseWriter, r *http.Request) {
	if !checkLoopback(w, r, a.port) {
		return
	}
	cfg := loadCDPConfig(a.baseDir)
	_, err := os.Stat(cfg.BrowserPath)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"cdpConfig":  cfg,
		"pathExists": err == nil,
		"candidates": detectInstalledBrowsers(),
		"launchArgs": buildCDPArgs(cfg),
	})
}

func (a *App) handleCDPConfigPost(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(w, r, a.port, a.token) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32*1024)
	var cfg CDPBrowserConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式错误"})
		return
	}
	if err := saveCDPConfig(a.baseDir, cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	shortcutErr := updateCDPShortcuts(cfg)
	invalidateHealthCache()
	msg := fmt.Sprintf("CDP 浏览器配置已保存（端口 %d，已同步 .env.local 与快捷方式）", cfg.Port)
	if shortcutErr != nil {
		msg = fmt.Sprintf("CDP 浏览器配置已保存（端口 %d，快捷方式更新提示：%s）", cfg.Port, shortcutErr.Error())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"message":    msg,
		"cdpConfig":  cfg,
		"pathExists": true,
		"launchArgs": buildCDPArgs(cfg),
		"health":     getHealth(a.baseDir, true),
	})
}

func (a *App) buildMux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "app": "msrewards-panel"})
	})
	mux.HandleFunc("/api/overview", a.handleOverview)
	mux.HandleFunc("/api/runs", a.handleRuns)
	mux.HandleFunc("/api/runs/", a.handleRunLog)
	mux.HandleFunc("/api/tasks/", a.handleTaskDetail)
	mux.HandleFunc("/api/cdp-config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			a.handleCDPConfigPost(w, r)
		} else {
			a.handleCDPConfigGet(w, r)
		}
	})
	mux.HandleFunc("/api/series", a.handleSeries)
	mux.HandleFunc("/api/state", a.handleState)
	mux.HandleFunc("/api/health", a.handleHealth)
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			a.handleConfigPost(w, r)
		} else {
			a.handleConfigGet(w, r)
		}
	})
	mux.HandleFunc("/api/secrets", a.handleSecretsPost)
	mux.HandleFunc("/api/secrets/import-har", a.handleImportHAR)
	mux.HandleFunc("/api/logs/stream", a.handleLogStream)
	mux.HandleFunc("/api/actions/", a.handleAction)
	mux.HandleFunc("/api/diagnostics/export", a.handleDiagnosticExport)

	sub, err := fs.Sub(embeddedPublic, "public")
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !checkLoopback(w, r, a.port) {
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			b, err := embeddedPublic.ReadFile("public/index.html")
			if err != nil {
				http.Error(w, "missing index.html", http.StatusInternalServerError)
				return
			}
			html := strings.ReplaceAll(string(b), "__PANEL_TOKEN__", a.token)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
			_, _ = w.Write([]byte(html))
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		fileServer.ServeHTTP(w, r)
	})
	return mux
}

func alreadyRunning(addr string) bool {
	c := &http.Client{Timeout: 600 * time.Millisecond}
	resp, err := c.Get("http://" + addr + "/api/ping")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func main() {
	addrFlag := flag.String("addr", "127.0.0.1:18920", "Listen address (loopback only)")
	dirFlag := flag.String("dir", "", "Path to D:\\msrewards directory")
	openFlag := flag.Bool("open", false, "Open browser after start (or focus existing instance)")
	noWidgetFlag := flag.Bool("no-widget", false, "Run headless without floating widget/tray")
	flag.Parse()

	host, port, err := net.SplitHostPort(*addrFlag)
	if err != nil || (host != "127.0.0.1" && host != "localhost") {
		os.Exit(2)
	}
	addr := net.JoinHostPort(host, port)
	urlStr := "http://" + addr

	if alreadyRunning(addr) {
		if *openFlag {
			openBrowser(urlStr)
		}
		return
	}

	baseDir := strings.TrimSpace(*dirFlag)
	if baseDir == "" {
		if exe, err := os.Executable(); err == nil {
			parent := filepath.Dir(filepath.Dir(exe))
			if _, e := os.Stat(filepath.Join(parent, "msrewards_ql.js")); e == nil {
				baseDir = parent
			}
		}
		if baseDir == "" {
			baseDir = `D:\msrewards`
		}
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if *openFlag {
			openBrowser(urlStr)
		}
		return
	}

	app := &App{
		baseDir: baseDir,
		addr:    addr,
		port:    port,
		token:   generateToken(),
	}

	srv := &http.Server{
		Handler:           app.buildMux(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	if *openFlag {
		go func() {
			time.Sleep(250 * time.Millisecond)
			openBrowser(urlStr)
		}()
	}

	if *noWidgetFlag {
		_ = srv.Serve(ln)
		return
	}

	go func() {
		_ = srv.Serve(ln)
	}()

	runWidgetLoop(app, urlStr)
}

func newTickerChan(sec int) <-chan time.Time {
	return time.After(time.Duration(sec) * time.Second)
}
