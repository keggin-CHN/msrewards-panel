package main

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type RunRecord struct {
	ID             string   `json:"id"`
	StartTime      string   `json:"startTime"`
	EndTime        string   `json:"endTime"`
	Date           string   `json:"date"`
	DurationSec    float64  `json:"durationSec"`
	ExitCode       *int     `json:"exitCode"`
	Status         string   `json:"status"` // running, ok, aborted, error
	AbortReason    string   `json:"abortReason"`
	InitialPoints  int      `json:"initialPoints"`
	TodayEarned    int      `json:"todayEarned"`
	SummaryTotal   int      `json:"summaryTotal"`
	StreakDays     int      `json:"streakDays"`
	ReadDone       int      `json:"readDone"`
	ReadMax        int      `json:"readMax"`
	ReadOK         bool     `json:"readOk"`
	SearchDone     int      `json:"searchDone"`
	SearchMax      int      `json:"searchMax"`
	SearchOK       bool     `json:"searchOk"`
	EdgeDone       int      `json:"edgeDone"`
	EdgeMax        int      `json:"edgeMax"`
	EdgeOK         bool     `json:"edgeOk"`
	MonthlyDone    int      `json:"monthlyDone"`
	MonthlyMax     int      `json:"monthlyMax"`
	MonthlyStatus  string   `json:"monthlyStatus"`
	DailySetDone   int      `json:"dailySetDone"`
	DailySetOK     bool     `json:"dailySetOk"`
	PromosOK       bool     `json:"promosOk"`
	PromosSummary  string   `json:"promosSummary"`
	SignOK         bool     `json:"signOk"`
	DesktopOK      bool     `json:"desktopOk"`
	DesktopStatus  string   `json:"desktopStatus"`
	ExploreDone    int      `json:"exploreDone"`
	ExploreMax     int      `json:"exploreMax"`
	ExploreLocked  int      `json:"exploreLocked"`
	ExploreOK      bool     `json:"exploreOk"`
	ExploreStatus  string   `json:"exploreStatus"`
	ClaimStatus    string   `json:"claimStatus"`
	ClaimOK        bool     `json:"claimOk"`
	ClaimPoints    int      `json:"claimPoints"`
	GoalsDone      int      `json:"goalsDone"`
	GoalsTotal     int      `json:"goalsTotal"`
	RegionOK       *bool    `json:"regionOk"`
	RegionDetail   string   `json:"regionDetail"`
	CDPConnected   bool     `json:"cdpConnected"`
	WarnCount      int      `json:"warnCount"`
	ErrCount       int      `json:"errCount"`
	LineCount      int      `json:"lineCount"`
	RestrictedNote []string `json:"restrictedNote,omitempty"`
	LogFile        string   `json:"-"`
	StartLine      int      `json:"-"`
	EndLine        int      `json:"-"`
}

type LogLine struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
	Level string `json:"level"` // ok, warn, err, sep, info
}

type SeriesPoint struct {
	ID     string `json:"id"`
	Time   string `json:"time"`
	Date   string `json:"date"`
	Points int    `json:"points"`
	Delta  int    `json:"delta"`
}

type DailyStat struct {
	Date         string `json:"date"`
	Runs         int    `json:"runs"`
	EndPoints    int    `json:"endPoints"`
	StartPoints  int    `json:"startPoints"`
	DeltaPoints  int    `json:"deltaPoints"`
	MaxRead      int    `json:"maxRead"`
	MaxSearch    int    `json:"maxSearch"`
	MaxEdge      int    `json:"maxEdge"`
	MaxStreak    int    `json:"maxStreak"`
	MaxGoalsDone int    `json:"maxGoalsDone"`
	MaxGoalsTot  int    `json:"maxGoalsTotal"`
	SignOK       bool   `json:"signOk"`
	DailySetOK   bool   `json:"dailySetOk"`
	PromosOK     bool   `json:"promosOk"`
}

var (
	reStart        = regexp.MustCompile(`^===== START (\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}) =====$`)
	reEnd          = regexp.MustCompile(`^===== END (\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}) \(exit=(-?\d+)\) =====$`)
	reInitPts      = regexp.MustCompile(`初始积分:\s*(\d+)`)
	reSignDone     = regexp.MustCompile(`签入已完成|App签入静默成功|签到 · ✅`)
	reStreak       = regexp.MustCompile(`(?:每日连续打卡[：:]\s*|连签\s*)(\d+)\s*天`)
	reReadProg     = regexp.MustCompile(`(?:阅读进度查询:|阅读进度:|阅读 · [^\d]*)\s*(\d+)/(\d+)`)
	reReadPair     = regexp.MustCompile(`阅读文章\s+\d+/\d+[^\d]*（(\d+)/(\d+)）`)
	reSearchProg   = regexp.MustCompile(`(?:搜索配额:\s*PC|搜索未满\s*PC:|PC 搜索 · [^\d]*|搜索任务完成！PC:\s*)\s*(\d+)/(\d+)`)
	reSearchCredit = regexp.MustCompile(`(?:记账成功\s*\+\d+（|本次未记账（|判定被限流，本轮收手（已记\s*)(\d+)/(\d+)`)
	reEdgeStep     = regexp.MustCompile(`Edge 浏览连签[：:]\s*第\s*(\d+)/(\d+)\s*次上报`)
	reEdgeSummary  = regexp.MustCompile(`Edge 浏览连签\s*·\s*(?:✅|⏳)?\s*(\d+)/(\d+)`)
	reMonthlyLine  = regexp.MustCompile(`月度计划 ·\s*(?:⏳|✅|⏭️)?\s*(.+)`)
	reMonthlyPair  = regexp.MustCompile(`(\d+)/(\d+)`)
	reDailySetLine = regexp.MustCompile(`每日活动 ·\s*(✅|⏳)?\s*(\d+)?`)
	rePromosDone   = regexp.MustCompile(`活动完成:\s*(\d+成功/\d+失败)`)
	reDesktopLine  = regexp.MustCompile(`桌面专属任务 ·\s*(.+)`)
	reDesktopDone  = regexp.MustCompile(`桌面应用每周专属任务[：:]\s*本次完成\s*(\d+)\s*张、失败\s*0\s*张，今日已解锁的都处理完了`)
	reExploreCheck = regexp.MustCompile(`在必应上浏览完成检查[：:]\s*已完成\s*(\d+)/(\d+)（[^）]*激活受理\s*(\d+)/(\d+)[^）]*另有\s*(\d+)\s*张锁定）`)
	reExploreWait  = regexp.MustCompile(`在必应上浏览[：:]\s*(\d+)\s*张已尝试待复查（已完成\s*(\d+)\s*张，锁定\s*(\d+)\s*张）`)
	reExploreDone  = regexp.MustCompile(`在必应上浏览[：:]\s*已完成\s*(\d+)\s*张(?:（另有\s*(\d+)\s*张未解锁）)?`)
	reClaimLine    = regexp.MustCompile(`领取积分 ·\s*(.+)`)
	reClaimSuccess = regexp.MustCompile(`已自动领取\s*(\d+)\s*积分`)
	reTodaySummary = regexp.MustCompile(`今日获取\s*\+?(\d+)\s*·\s*总积分\s*(\d+)`)
	reGoals        = regexp.MustCompile(`达标\s*(\d+)/(\d+)`)
	reElapsed      = regexp.MustCompile(`用时\s*([\d.]+)\s*秒`)
	reAbort        = regexp.MustCompile(`🛑\s*(.+)`)
	reRegionOK     = regexp.MustCompile(`出口检测通过（([^）]+)）｜(.+)`)
	reRegionFail   = regexp.MustCompile(`出口非大陆[：:]\s*(.+)`)
)

func classifyLogLine(line string) string {
	switch {
	case strings.HasPrefix(line, "===== "):
		return "sep"
	case strings.Contains(line, "🔴") || strings.Contains(line, "🛑") || strings.Contains(line, "❌") || strings.Contains(line, "失败") && !strings.Contains(line, "0失败"):
		return "err"
	case strings.Contains(line, "🟡") || strings.Contains(line, "🟠") || strings.Contains(line, "⚠️") || strings.Contains(line, "未受理") || strings.Contains(line, "超时"):
		return "warn"
	case strings.Contains(line, "✅") || strings.Contains(line, "🟢") || strings.Contains(line, "🎉") || strings.Contains(line, "静默成功"):
		return "ok"
	default:
		return "info"
	}
}

func readLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	first := true
	for sc.Scan() {
		txt := sc.Text()
		if first {
			txt = strings.TrimPrefix(txt, "\ufeff")
			first = false
		}
		lines = append(lines, strings.TrimRight(txt, "\r"))
	}
	return lines, sc.Err()
}

func parseRunsFromFile(path string) ([]RunRecord, error) {
	lines, err := readLines(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var runs []RunRecord
	var cur *RunRecord
	inSummary := false
	base := filepath.Base(path)

	finalize := func() {
		if cur == nil {
			return
		}
		if cur.Status == "" {
			if cur.ExitCode == nil {
				cur.Status = "running"
			} else if cur.AbortReason != "" {
				cur.Status = "aborted"
			} else if *cur.ExitCode == 0 {
				cur.Status = "ok"
			} else {
				cur.Status = "error"
			}
		}
		if cur.DurationSec == 0 && cur.StartTime != "" && cur.EndTime != "" {
			t1, e1 := time.ParseInLocation("2006-01-02 15:04:05", cur.StartTime, time.Local)
			t2, e2 := time.ParseInLocation("2006-01-02 15:04:05", cur.EndTime, time.Local)
			if e1 == nil && e2 == nil {
				cur.DurationSec = t2.Sub(t1).Seconds()
			}
		}
		cur.LineCount = cur.EndLine - cur.StartLine + 1
		if cur.LineCount < 0 {
			cur.LineCount = 0
		}
		runs = append(runs, *cur)
		cur = nil
		inSummary = false
	}

	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if m := reStart.FindStringSubmatch(line); m != nil {
			if cur != nil {
				cur.EndLine = i - 1
				if cur.ExitCode == nil {
					cur.Status = "aborted"
					if cur.AbortReason == "" {
						cur.AbortReason = "未检测到结束标记（可能被中止或覆盖）"
					}
				}
				finalize()
			}
			ts := m[1]
			date := ts[:10]
			id := strings.NewReplacer("-", "", " ", "-", ":", "").Replace(ts)
			cur = &RunRecord{
				ID:        id,
				StartTime: ts,
				Date:      date,
				ReadMax:   30,
				SearchMax: 120,
				EdgeMax:   6,
				LogFile:   base,
				StartLine: i,
				EndLine:   i,
			}
			inSummary = false
			continue
		}
		if cur == nil {
			continue
		}
		cur.EndLine = i

		if m := reEnd.FindStringSubmatch(line); m != nil {
			cur.EndTime = m[1]
			code, _ := strconv.Atoi(m[2])
			cur.ExitCode = &code
			finalize()
			continue
		}

		lvl := classifyLogLine(line)
		if lvl == "warn" {
			cur.WarnCount++
		} else if lvl == "err" {
			cur.ErrCount++
		}

		if strings.Contains(line, "本轮结果") {
			inSummary = true
		}
		if strings.Contains(line, "受限制未完成") {
			inSummary = false
		}

		if m := reInitPts.FindStringSubmatch(line); m != nil {
			if v, err := strconv.Atoi(m[1]); err == nil && v > 0 {
				cur.InitialPoints = v
			}
		}
		if m := reRegionOK.FindStringSubmatch(line); m != nil {
			ok := true
			cur.RegionOK = &ok
			cur.RegionDetail = m[1] + "｜" + redactIPHint(m[2])
		}
		if m := reRegionFail.FindStringSubmatch(line); m != nil {
			ok := false
			cur.RegionOK = &ok
			cur.RegionDetail = m[1]
		}
		if m := reAbort.FindStringSubmatch(line); m != nil {
			cur.AbortReason = m[1]
		}
		if reSignDone.MatchString(line) {
			cur.SignOK = true
		}
		if m := reStreak.FindStringSubmatch(line); m != nil {
			if v, err := strconv.Atoi(m[1]); err == nil && v > cur.StreakDays {
				cur.StreakDays = v
			}
		}
		if m := reReadProg.FindStringSubmatch(line); m != nil {
			d, _ := strconv.Atoi(m[1])
			mx, _ := strconv.Atoi(m[2])
			if mx > 0 {
				cur.ReadDone, cur.ReadMax = d, mx
				if d >= mx {
					cur.ReadOK = true
				}
			}
		}
		if m := reReadPair.FindStringSubmatch(line); m != nil {
			d, _ := strconv.Atoi(m[1])
			mx, _ := strconv.Atoi(m[2])
			if mx > 0 {
				cur.ReadDone, cur.ReadMax = d, mx
				if d >= mx {
					cur.ReadOK = true
				}
			}
		}
		if m := reSearchProg.FindStringSubmatch(line); m != nil {
			d, _ := strconv.Atoi(m[1])
			mx, _ := strconv.Atoi(m[2])
			if mx > 0 {
				cur.SearchDone, cur.SearchMax = d, mx
				if d >= mx {
					cur.SearchOK = true
				}
			}
		}
		if m := reSearchCredit.FindStringSubmatch(line); m != nil {
			d, _ := strconv.Atoi(m[1])
			mx, _ := strconv.Atoi(m[2])
			if mx > 0 && d >= cur.SearchDone {
				cur.SearchDone, cur.SearchMax = d, mx
				if d >= mx {
					cur.SearchOK = true
				}
			}
		}
		if m := reEdgeStep.FindStringSubmatch(line); m != nil {
			d, _ := strconv.Atoi(m[1])
			mx, _ := strconv.Atoi(m[2])
			if mx > 0 {
				cur.EdgeDone, cur.EdgeMax = d, mx
				if d >= mx {
					cur.EdgeOK = true
				}
			}
		}
		if m := reEdgeSummary.FindStringSubmatch(line); m != nil {
			d, _ := strconv.Atoi(m[1])
			mx, _ := strconv.Atoi(m[2])
			if mx > 0 {
				cur.EdgeDone, cur.EdgeMax = d, mx
				if d >= mx {
					cur.EdgeOK = true
				}
			}
		}
		if strings.Contains(line, "CDP 已连接") || strings.Contains(line, "经由 CDP 页面通道交卷成功") {
			cur.CDPConnected = true
		}
		if m := rePromosDone.FindStringSubmatch(line); m != nil {
			cur.PromosSummary = m[1]
			cur.PromosOK = strings.Contains(m[1], "/0失败")
		}
		if strings.Contains(line, "活动卡片已完成") || strings.Contains(line, "活动卡片 · ✅") {
			cur.PromosOK = true
		}
		if strings.Contains(line, "每日活动已全部完成") {
			cur.DailySetOK = true
		}
		if m := reMonthlyLine.FindStringSubmatch(line); m != nil {
			cur.MonthlyStatus = strings.TrimSpace(m[1])
			if pm := reMonthlyPair.FindStringSubmatch(m[1]); pm != nil {
				cur.MonthlyDone, _ = strconv.Atoi(pm[1])
				cur.MonthlyMax, _ = strconv.Atoi(pm[2])
			}
		}
		if m := reDailySetLine.FindStringSubmatch(line); m != nil {
			if m[1] == "✅" {
				cur.DailySetOK = true
			}
			if m[2] != "" {
				cur.DailySetDone, _ = strconv.Atoi(m[2])
			}
		}
		if m := reDesktopLine.FindStringSubmatch(line); m != nil {
			cur.DesktopStatus = strings.TrimSpace(m[1])
			if strings.Contains(m[1], "✅") {
				cur.DesktopOK = true
			}
		}
		if reDesktopDone.MatchString(line) {
			cur.DesktopOK = true
			cur.DesktopStatus = "今日已解锁的都处理完了"
		}
		if m := reExploreCheck.FindStringSubmatch(line); m != nil {
			d, _ := strconv.Atoi(m[1])
			mx, _ := strconv.Atoi(m[2])
			act, _ := strconv.Atoi(m[3])
			actMx, _ := strconv.Atoi(m[4])
			lk, _ := strconv.Atoi(m[5])
			cur.ExploreDone, cur.ExploreMax, cur.ExploreLocked = d, mx, lk
			if mx > 0 && d >= mx {
				cur.ExploreOK = true
				cur.ExploreStatus = "今日已解锁全部完成"
			} else {
				cur.ExploreStatus = "已激活 " + strconv.Itoa(act) + "/" + strconv.Itoa(actMx) + "（待入账，锁定 " + strconv.Itoa(lk) + "）"
			}
		}
		if m := reExploreWait.FindStringSubmatch(line); m != nil {
			todo, _ := strconv.Atoi(m[1])
			d, _ := strconv.Atoi(m[2])
			lk, _ := strconv.Atoi(m[3])
			cur.ExploreDone, cur.ExploreMax, cur.ExploreLocked = d, d+todo, lk
			cur.ExploreStatus = strconv.Itoa(todo) + " 张已激活待复查（锁定 " + strconv.Itoa(lk) + "）"
		}
		if m := reExploreDone.FindStringSubmatch(line); m != nil {
			d, _ := strconv.Atoi(m[1])
			lk, _ := strconv.Atoi(m[2])
			cur.ExploreDone, cur.ExploreMax, cur.ExploreLocked = d, d, lk
			cur.ExploreOK = true
			if lk > 0 {
				cur.ExploreStatus = "已完成 " + strconv.Itoa(d) + " 张（锁定 " + strconv.Itoa(lk) + "）"
			} else {
				cur.ExploreStatus = "已完成 " + strconv.Itoa(d) + " 张"
			}
		}
		if m := reClaimLine.FindStringSubmatch(line); m != nil {
			cur.ClaimStatus = strings.TrimSpace(m[1])
			if strings.Contains(m[1], "✅") {
				cur.ClaimOK = true
			}
		}
		if m := reClaimSuccess.FindStringSubmatch(line); m != nil {
			pts, _ := strconv.Atoi(m[1])
			cur.ClaimOK = true
			cur.ClaimPoints = pts
			cur.ClaimStatus = "已自动领取 +" + m[1] + " 分"
		}
		if m := reTodaySummary.FindStringSubmatch(line); m != nil {
			cur.TodayEarned, _ = strconv.Atoi(m[1])
			cur.SummaryTotal, _ = strconv.Atoi(m[2])
		}
		if m := reGoals.FindStringSubmatch(line); m != nil {
			cur.GoalsDone, _ = strconv.Atoi(m[1])
			cur.GoalsTotal, _ = strconv.Atoi(m[2])
		}
		if strings.Contains(line, "本轮结束") {
			if m := reElapsed.FindStringSubmatch(line); m != nil {
				cur.DurationSec, _ = strconv.ParseFloat(m[1], 64)
			}
		}
		if inSummary && strings.Contains(line, "阅读 · ✅") {
			cur.ReadOK = true
		}
		if inSummary && strings.Contains(line, "PC 搜索 · ✅") {
			cur.SearchOK = true
		}
		if inSummary && strings.Contains(line, "Edge 浏览连签 · ✅") {
			cur.EdgeOK = true
		}
		if strings.HasPrefix(line, "· ") && (strings.Contains(line, "未") || strings.Contains(line, "拒绝")) {
			cur.RestrictedNote = append(cur.RestrictedNote, strings.TrimPrefix(line, "· "))
		}
	}

	finalize()
	return runs, nil
}

func redactIPHint(s string) string {
	// Keep concise provider=CC form while removing verbose IPv6/IPv4 inside parentheses for overview badge
	reParens := regexp.MustCompile(`\([^)]*\)`)
	return strings.TrimSpace(reParens.ReplaceAllString(s, ""))
}

func loadAllRuns(baseDir string) []RunRecord {
	var all []RunRecord
	oldPath := filepath.Join(baseDir, "msrewards_local.log.old")
	curPath := filepath.Join(baseDir, "msrewards_local.log")
	if r, err := parseRunsFromFile(oldPath); err == nil {
		all = append(all, r...)
	}
	if r, err := parseRunsFromFile(curPath); err == nil {
		all = append(all, r...)
	}
	// Deduplicate by ID keeping latest occurrence
	seen := make(map[string]RunRecord, len(all))
	for _, r := range all {
		seen[r.ID] = r
	}
	out := make([]RunRecord, 0, len(seen))
	for _, r := range seen {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].StartTime < out[j].StartTime
	})
	return out
}

func loadRunLog(baseDir, runID, levelFilter, query string) (*RunRecord, []LogLine, error) {
	runs := loadAllRuns(baseDir)
	var target *RunRecord
	for i := range runs {
		if runs[i].ID == runID {
			cp := runs[i]
			target = &cp
			break
		}
	}
	if target == nil {
		return nil, nil, os.ErrNotExist
	}
	path := filepath.Join(baseDir, target.LogFile)
	lines, err := readLines(path)
	if err != nil {
		return target, nil, err
	}
	start := target.StartLine
	end := target.EndLine
	if start < 0 {
		start = 0
	}
	if end >= len(lines) {
		end = len(lines) - 1
	}
	q := strings.ToLower(strings.TrimSpace(query))
	lf := strings.ToLower(strings.TrimSpace(levelFilter))
	var out []LogLine
	for i := start; i <= end; i++ {
		safe := redactSecrets(lines[i])
		lvl := classifyLogLine(safe)
		if lf != "" && lf != "all" && lvl != lf {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(safe), q) {
			continue
		}
		out = append(out, LogLine{
			Index: i - start + 1,
			Text:  safe,
			Level: lvl,
		})
	}
	return target, out, nil
}

func buildSeriesAndDaily(runs []RunRecord, rangeStr string) ([]SeriesPoint, []DailyStat) {
	now := time.Now()
	var cutoff time.Time
	switch rangeStr {
	case "7d":
		cutoff = now.AddDate(0, 0, -7)
	case "30d":
		cutoff = now.AddDate(0, 0, -30)
	}

	var pts []SeriesPoint
	dailyMap := make(map[string]*DailyStat)
	prevPts := 0

	for _, r := range runs {
		t, err := time.ParseInLocation("2006-01-02 15:04:05", r.StartTime, time.Local)
		if err != nil {
			continue
		}
		if !cutoff.IsZero() && t.Before(cutoff) {
			if r.InitialPoints > 0 {
				prevPts = r.InitialPoints
			}
			continue
		}
		if r.InitialPoints > 0 {
			delta := 0
			if prevPts > 0 {
				delta = r.InitialPoints - prevPts
			}
			pts = append(pts, SeriesPoint{
				ID:     r.ID,
				Time:   r.StartTime,
				Date:   r.Date,
				Points: r.InitialPoints,
				Delta:  delta,
			})
			prevPts = r.InitialPoints
		}

		ds, ok := dailyMap[r.Date]
		if !ok {
			ds = &DailyStat{Date: r.Date}
			dailyMap[r.Date] = ds
		}
		ds.Runs++
		if r.InitialPoints > 0 {
			if ds.StartPoints == 0 {
				ds.StartPoints = r.InitialPoints
			}
			ds.EndPoints = r.InitialPoints
		}
		if r.ReadDone > ds.MaxRead {
			ds.MaxRead = r.ReadDone
		}
		if r.SearchDone > ds.MaxSearch {
			ds.MaxSearch = r.SearchDone
		}
		if r.EdgeDone > ds.MaxEdge {
			ds.MaxEdge = r.EdgeDone
		}
		if r.StreakDays > ds.MaxStreak {
			ds.MaxStreak = r.StreakDays
		}
		if r.GoalsDone > ds.MaxGoalsDone {
			ds.MaxGoalsDone = r.GoalsDone
			ds.MaxGoalsTot = r.GoalsTotal
		}
		ds.SignOK = ds.SignOK || r.SignOK
		ds.DailySetOK = ds.DailySetOK || r.DailySetOK
		ds.PromosOK = ds.PromosOK || r.PromosOK
	}

	var daily []DailyStat
	for _, ds := range dailyMap {
		daily = append(daily, *ds)
	}
	sort.Slice(daily, func(i, j int) bool {
		return daily[i].Date < daily[j].Date
	})
	prevDayEnd := 0
	for i := range daily {
		if daily[i].EndPoints > 0 {
			if prevDayEnd > 0 {
				daily[i].DeltaPoints = daily[i].EndPoints - prevDayEnd
			} else if daily[i].StartPoints > 0 {
				daily[i].DeltaPoints = daily[i].EndPoints - daily[i].StartPoints
			}
			prevDayEnd = daily[i].EndPoints
		}
	}
	return pts, daily
}

func readTailLines(path string, maxLines int) ([]LogLine, int64) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0
	}
	size := int64(len(data))
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	rawLines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	// Remove trailing empty line
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}
	start := 0
	if len(rawLines) > maxLines {
		start = len(rawLines) - maxLines
	}
	out := make([]LogLine, 0, len(rawLines)-start)
	for i := start; i < len(rawLines); i++ {
		safe := redactSecrets(rawLines[i])
		out = append(out, LogLine{
			Index: i + 1,
			Text:  safe,
			Level: classifyLogLine(safe),
		})
	}
	return out, size
}
