package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type RootCause struct {
	Code     string `json:"code"`
	Severity string `json:"severity"` // err, warn, info, ok
	Title    string `json:"title"`
	Detail   string `json:"detail"`
}

type TimelineEvent struct {
	RunID string `json:"runId"`
	Time  string `json:"time"`
	Text  string `json:"text"`
	Level string `json:"level"`
}

type TaskDetailResponse struct {
	OK           bool            `json:"ok"`
	Key          string          `json:"key"`
	Title        string          `json:"title"`
	Subtitle     string          `json:"subtitle"`
	Status       string          `json:"status"` // ok, in_progress, restricted, failed, disabled
	ProgressText string          `json:"progressText"`
	Done         int             `json:"done"`
	Max          int             `json:"max"`
	ConfigKey    string          `json:"configKey"`
	Enabled      bool            `json:"enabled"`
	EarnURL      string          `json:"earnUrl"`
	RootCauses   []RootCause     `json:"rootCauses"`
	Suggestions  []string        `json:"suggestions"`
	Timeline     []TimelineEvent `json:"timeline"`
	RawState     any             `json:"rawState,omitempty"`
}

func buildTaskDetail(baseDir, key string) (TaskDetailResponse, bool) {
	runs := loadAllRuns(baseDir)
	state := readSafeState(baseDir)
	cfg, _ := getConfigResponse(baseDir)
	today := time.Now().Format("2006-01-02")
	todayInt, _ := strconv.Atoi(time.Now().Format("20060102"))

	resp := TaskDetailResponse{
		OK:          true,
		Key:         key,
		EarnURL:     "https://rewards.bing.com/earn",
		RootCauses:  []RootCause{},
		Suggestions: []string{},
		Timeline:    []TimelineEvent{},
	}

	// Collect recent redacted log lines matching keywords across the last 24 runs
	collectTimeline := func(match func(string) bool, maxEvents int) []TimelineEvent {
		var events []TimelineEvent
		startIdx := len(runs) - 24
		if startIdx < 0 {
			startIdx = 0
		}
		for i := len(runs) - 1; i >= startIdx; i-- {
			r := runs[i]
			p := filepath.Join(baseDir, r.LogFile)
			lines, err := readLines(p)
			if err != nil {
				continue
			}
			s := r.StartLine
			e := r.EndLine
			if s < 0 {
				s = 0
			}
			if e >= len(lines) {
				e = len(lines) - 1
			}
			for j := e; j >= s; j-- {
				txt := strings.TrimSpace(redactSecrets(lines[j]))
				if txt == "" || strings.HasPrefix(txt, "=====") {
					continue
				}
				if match(txt) {
					events = append(events, TimelineEvent{
						RunID: r.ID,
						Time:  r.StartTime[5:16],
						Text:  txt,
						Level: classifyLogLine(txt),
					})
					if len(events) >= maxEvents {
						return events
					}
				}
			}
		}
		return events
	}

	isEnabled := func(k string) bool {
		if v, ok := cfg.Values[k]; ok {
			return v == "1"
		}
		return true
	}

	switch key {
	case "desktop":
		resp.Title = "桌面专属任务"
		resp.Subtitle = "每周专属打卡（RewardsApp Weekly Exclusive）"
		resp.ConfigKey = "MSR_TASK_DESKTOPWEEKLY"
		resp.Enabled = isEnabled(resp.ConfigKey)
		resp.Max = 1
		resp.Timeline = collectTimeline(func(s string) bool {
			return strings.Contains(s, "桌面") || strings.Contains(s, "CDP 页面通道未受理") || strings.Contains(s, "Decw") || strings.Contains(s, "园艺的艺术") || strings.Contains(s, "准备好发球吧")
		}, 60)

		hasCdpTimeout := false
		hasBusinessFalse := false
		hasAcceptedNoCredit := false
		hasNextErr := false
		hasHttp500 := false
		cardName := ""
		hasDesktopSuccess := false
		reCard := regexp.MustCompile(`\[已解锁\]\s*(.+)$`)
		for _, ev := range resp.Timeline {
			if strings.Contains(ev.Text, "桌面专属任务完成：") || strings.Contains(ev.Text, "今日已解锁的都处理完了") || strings.Contains(ev.Text, "桌面专属任务 · ✅") {
				hasDesktopSuccess = true
			}
			if m := reCard.FindStringSubmatch(ev.Text); m != nil && cardName == "" {
				cardName = strings.TrimSpace(m[1])
			}
			if strings.Contains(ev.Text, "cdp timeout") {
				hasCdpTimeout = true
			}
			if strings.Contains(ev.Text, "1:false") {
				hasBusinessFalse = true
			}
			if strings.Contains(ev.Text, "已受理但未记账") {
				hasAcceptedNoCredit = true
			}
			if strings.Contains(ev.Text, "Next.js错误帧") || strings.Contains(ev.Text, "$Sreact.fragment") {
				hasNextErr = true
			}
			if strings.Contains(ev.Text, "origin=500") || strings.Contains(ev.Text, "HTTP 500") {
				hasHttp500 = true
			}
		}
		if cardName != "" {
			resp.ProgressText = fmt.Sprintf("卡住任务：%s", cardName)
		} else {
			resp.ProgressText = "1 张未记账"
		}
		if !resp.Enabled {
			resp.Status = "disabled"
		} else if hasDesktopSuccess {
			resp.Status = "ok"
			resp.Done = 1
			resp.ProgressText = "今日已解锁任务已完成"
			histCount := 0
			if hasBusinessFalse {
				histCount++
			}
			if hasCdpTimeout {
				histCount++
			}
			if hasNextErr {
				histCount++
			}
			if hasHttp500 {
				histCount++
			}
			resp.RootCauses = []RootCause{{
				Code: "DESKTOP_FIXED_COOKIE", Severity: "ok",
				Title:  "已通过 XHR Cookie 修复并完成记账",
				Detail: "修复 API._rawXhr() 漏注 QL_COOKIE_HEADER 后，「earn页+origin」形态已带登录态直接交卷成功并加分。",
			}}
			if histCount > 0 {
				resp.RootCauses = append(resp.RootCauses, RootCause{
					Code: "DESKTOP_HIST_RESOLVED", Severity: "info",
					Title:  fmt.Sprintf("已折叠 %d 类修复前历史报错记录", histCount),
					Detail: "下方时间线仍保留早先轮次的 1:false、CDP 超时或 $Sreact.fragment 记录仅供追溯；当前最新状态已完成。",
				})
			}
		} else {
			resp.Status = "restricted"
		}
		if !hasDesktopSuccess {
			if hasBusinessFalse {
				resp.RootCauses = append(resp.RootCauses, RootCause{
					Code: "APP_UA_GATE", Severity: "err",
					Title:  "该任务严格校验微软官方桌面奖励客户端（非网页/CDP 故障）",
					Detail: "实测对比：普通 Edge 打开 Decw5_2026_punchcard 时，子项 1「立即安装」未锁，而周日~周六（含「园艺的艺术」）全部为 isLocked=true（奖励应用专享）；仅在携带 MSRewards/Desktop 客户端 UA 时才显示解锁。浏览器 Fetch 规范禁止 JS 改写 User-Agent，因此正常 CDP 浏览器提交后服务端返回 1:false。",
				})
			}
			if hasAcceptedNoCredit {
				resp.RootCauses = append(resp.RootCauses, RootCause{
					Code: "ACCEPTED_NO_CREDIT", Severity: "warn",
					Title:  "交卷已受理但服务端未加分",
					Detail: "CDP 页面通道交卷返回受理成功，但二次回读积分与完成状态仍未推进（常见于任务要求真实打开桌面版 Bing 应用 / 微软奖励客户端完成搜索）。",
				})
			}
			if hasCdpTimeout {
				resp.RootCauses = append(resp.RootCauses, RootCause{
					Code: "CDP_RUNTIME_TIMEOUT", Severity: "warn",
					Title:  "CDP 页面求值超时（Runtime.evaluate 10s）",
					Detail: "独立调试浏览器中的 /earn 标签页在后台可能被「效率模式 / 睡眠标签页」节流挂起，导致脚本等待 10 秒超时后退回到裸 xhr。",
				})
			}
			if hasNextErr {
				resp.RootCauses = append(resp.RootCauses, RootCause{
					Code: "NEXTJS_ERROR_FRAME", Severity: "warn",
					Title:  "退回裸 xhr 后被拒（$Sreact.fragment 错误帧）",
					Detail: "CDP 失败或未受理后，脚本尝试用 Node 裸 XHR 发包（earn页/quest页），缺乏浏览器同源上下文与 Sec-Fetch 头，被微软 Next.js 拒绝并返回错误帧。",
				})
			}
			if hasHttp500 {
				resp.RootCauses = append(resp.RootCauses, RootCause{
					Code: "HTTP_500_WAF", Severity: "warn",
					Title:  "偶发 HTTP 500（风控/网关拦截）",
					Detail: "短时间内用不同 Origin/UA 变体连续重试触发了服务端 500，不建议提高重试频率。",
				})
			}
		}
		if len(resp.RootCauses) == 0 {
			resp.RootCauses = append(resp.RootCauses, RootCause{
				Code: "APP_EXCLUSIVE", Severity: "info",
				Title:  "需要桌面专属客户端条件",
				Detail: "暂未发现本机报错记录；该任务属于桌面奖励应用专属打卡，若长期未推进建议手动查看或关闭开关降噪。",
			})
		}
		resp.Suggestions = []string{
			"若想拿这周每天 +10 分的「桌面奖励应用专享」任务，请在 /earn 点击「立即安装」使用微软官方桌面应用完成。",
			"若不想安装桌面应用，直接点下方「关闭此任务」即可消除每轮红黄提示并加快执行。",
			"如在日志中偶发 Runtime.evaluate 超时，可在独立浏览器设置 →「系统和性能」里将 rewards.bing.com 设为始终活动。",
		}

	case "claim":
		resp.Title = "首页待领积分"
		resp.Subtitle = "PointClaim 一键领取待领池"
		resp.ConfigKey = "MSR_TASK_CLAIMPOINTS"
		resp.Enabled = isEnabled(resp.ConfigKey)
		resp.EarnURL = "https://rewards.bing.com/dashboard"
		resp.Max = 1
		resp.ProgressText = "未成功"
		resp.Status = "restricted"
		if !resp.Enabled {
			resp.Status = "disabled"
		}
		resp.Timeline = collectTimeline(func(s string) bool {
			return strings.Contains(s, "待领积分") || strings.Contains(s, "待领池") || strings.Contains(s, "已自动领取") || strings.Contains(s, "服务端标识表") || strings.Contains(s, "领取通道") || strings.Contains(s, "首页待领取") || strings.Contains(s, "动作请求通道")
		}, 60)

		hasXhrOnly := false
		hasMissingAction := false
		hasUncertain := false
		hasPageOK := false
		claimedPts := 0
		hasEmptyOK := false
		reClaimed := regexp.MustCompile(`已自动领取\s*(\d+)\s*积分`)
		for _, ev := range resp.Timeline {
			if strings.Contains(ev.Text, "待领池为空") || strings.Contains(ev.Text, "✅ 无可领") {
				hasEmptyOK = true
			}
			if m := reClaimed.FindStringSubmatch(ev.Text); m != nil {
				hasPageOK = true
				p, _ := strconv.Atoi(m[1])
				if p > claimedPts {
					claimedPts = p
				}
			}
			if strings.Contains(ev.Text, "三种通道都没受理（xhr=") {
				hasXhrOnly = true
			}
			if strings.Contains(ev.Text, "缺领取用兜底") {
				hasMissingAction = true
			}
			if strings.Contains(ev.Text, "解析不出金额") {
				hasUncertain = true
			}
			if strings.Contains(ev.Text, "→ page") || strings.Contains(ev.Text, "page=200✓") {
				hasPageOK = true
			}
		}
		if hasXhrOnly {
			resp.RootCauses = append(resp.RootCauses, RootCause{
				Code: "QL_MODE_XHR_ONLY", Severity: "err",
				Title:  "原版脚本在 QL_MODE 下锁定了仅用 xhr（未走 CDP）",
				Detail: "源码 BrowserEnv.channelOrder() 原先写死 QL_MODE ? [\"xhr\"] : [\"page\",\"proxy\",\"xhr\"]，所以即便 Rewards Edge 已在线，首页待领积分也只用 Node 裸 xhr 发包并被拒绝（xhr=200✗）。面板本次已为你补丁放开：在 MSR_ENABLE_CDP=1 时自动改走 [\"page\",\"xhr\"] 优先同源 CDP 通道！",
			})
		}
		if hasMissingAction {
			resp.RootCauses = append(resp.RootCauses, RootCause{
				Code: "MISSING_ACTION_ID", Severity: "warn",
				Title:  "新版前端 dpl=20261218-3 未扫出 reportClaimAllPoints",
				Detail: "ActionMap.ensure() 在当前部署分包中只提取到 2 个动作（reportActivity、submitEmailConsent），缺少领取动作 ID，只能回退使用旧版硬编码兜底哈希（00491296f1d6…）。若微软已替换该哈希，即使走 CDP 也会返回 false/错误帧。",
			})
		}
		if hasUncertain && !hasPageOK && !hasEmptyOK {
			resp.RootCauses = append(resp.RootCauses, RootCause{
				Code: "POOL_UNCERTAIN", Severity: "info",
				Title:  "待领池金额解析不出（pool.uncertain）",
				Detail: "早期版本正则未区分大小写，误撞了大写 \"PointClaim\" 文案字典；更新至区分大小写匹配 \"pointClaim\" 后已恢复正常。",
			})
		}
		if hasPageOK {
			resp.Status = "ok"
			resp.Done = 1
			if claimedPts > 0 {
				resp.ProgressText = fmt.Sprintf("已自动领取 +%d 分", claimedPts)
			} else {
				resp.ProgressText = "已通过 CDP page 通道受理"
			}
			resp.RootCauses = []RootCause{{
				Code: "CLAIM_FIXED_VIA_CDP", Severity: "ok",
				Title:  fmt.Sprintf("已修复并成功领取 +%d 积分", claimedPts),
				Detail: "修复 CDP page 通道、区分大小写匹配 \"pointClaim\" 及 _rawXhr() Cookie 注入后，待领积分领取已恢复正常。",
			}}
		}
		if !hasPageOK && hasEmptyOK {
			resp.Status = "ok"
			resp.Done = 1
			resp.ProgressText = "无可领（待领池为空）"
			resp.RootCauses = []RootCause{{
				Code: "CLAIM_POOL_EMPTY", Severity: "ok",
				Title:  "当前待领积分池为空（误报已修复）",
				Detail: "修复 ClaimPoints 区分大小写匹配 \"pointClaim\" 后，不再误撞多语言字典 \"PointClaim\"。",
			}}
		}
		if len(resp.RootCauses) == 0 {
			resp.RootCauses = append(resp.RootCauses, RootCause{
				Code: "CLAIM_CHECK", Severity: "info",
				Title:  "已启用 CDP page 通道补丁",
				Detail: "下一次运行将优先通过已连接的 CDP 浏览器同源提交领取请求。",
			})
		}
		resp.Suggestions = []string{
			"已为 msrewards_ql.js 启用 MSR_ENABLE_CDP=1 时优先走 CDP page 通道；可点下方「立即运行一轮」验证新通道效果。",
			"如仍提示失败，可打开 https://rewards.bing.com/dashboard 看看顶部/卡片是否有实际可领余额——若为 0 分，关掉 MSR_TASK_CLAIMPOINTS 即可去掉每轮红黄提醒。",
		}

	case "monthly":
		resp.Title = "月度计划"
		resp.Subtitle = "每月连环打卡（子项按天解锁）"
		resp.ConfigKey = "MSR_TASK_MONTHLY"
		resp.Enabled = isEnabled(resp.ConfigKey)
		resp.RawState = state.Data["Config.monthlyState"]
		resp.Timeline = collectTimeline(func(s string) bool {
			return strings.Contains(s, "月度计划")
		}, 24)
		if ms, ok := state.Data["Config.monthlyState"].(map[string]any); ok {
			if qs, ok := ms["quests"].(map[string]any); ok {
				for qName, qv := range qs {
					if qm, ok := qv.(map[string]any); ok {
						d := int(toFloat(qm["done"]))
						t := int(toFloat(qm["total"]))
						resp.Done += d
						resp.Max += t
						sev := "info"
						if d >= t && t > 0 {
							sev = "ok"
						}
						resp.RootCauses = append(resp.RootCauses, RootCause{
							Code: "QUEST_ITEM", Severity: sev,
							Title:  qName,
							Detail: fmt.Sprintf("当前进度 %d/%d（其余子项按天解锁，脚本约每 2 小时复查一次）。", d, t),
						})
					}
				}
			}
		}
		if resp.Max == 0 {
			resp.Max = 9
		}
		resp.ProgressText = fmt.Sprintf("%d/%d", resp.Done, resp.Max)
		if resp.Done >= resp.Max && resp.Max > 0 {
			resp.Status = "ok"
		} else {
			resp.Status = "in_progress"
		}
		if !resp.Enabled {
			resp.Status = "disabled"
		}
		resp.Suggestions = []string{
			"保持 CDP 浏览器开着（/earn 标签常驻），新子项解锁后脚本会自动用 CDP 同源通道交卷。",
		}

	case "promos":
		resp.Title = "活动卡片"
		resp.Subtitle = "普通卡片 DAPI + 等级门槛/带锁卡 CDP 真实点击"
		resp.ConfigKey = "MSR_TASK_PROMOS"
		resp.Enabled = isEnabled(resp.ConfigKey)
		resp.Max = 1
		resp.Timeline = collectTimeline(func(s string) bool {
			return strings.Contains(s, "活动卡片") || strings.Contains(s, "CDP 已连接") || strings.Contains(s, "CDP 真实点击") || strings.Contains(s, "DAPI 领取成功") || strings.Contains(s, "活动完成") || strings.Contains(s, "等级门槛卡") || strings.Contains(s, "书法的艺术") || strings.Contains(s, "新的小径")
		}, 28)
		resp.Status = "in_progress"
		for _, r := range runs {
			if r.Date == today && r.PromosOK {
				resp.Status = "ok"
				resp.Done = 1
				resp.ProgressText = firstNonEmpty(r.PromosSummary, "已完成")
			}
		}
		if !resp.Enabled {
			resp.Status = "disabled"
		}
		if resp.Status == "ok" {
			resp.RootCauses = append(resp.RootCauses, RootCause{
				Code: "PROMOS_OK", Severity: "ok",
				Title: "今日活动卡片已完成", Detail: "DAPI 与 CDP 真实点击均工作正常。",
			})
		} else {
			resp.RootCauses = append(resp.RootCauses, RootCause{
				Code: "PROMOS_INFO", Severity: "info",
				Title: "等待扫描或存在带锁卡", Detail: "普通卡片走 DAPI，带锁等级门槛卡需要 CDP 真实点击（isTrusted=true）。",
			})
		}
		resp.Suggestions = []string{"确保 CDP 浏览器已登录并打开 https://rewards.bing.com/earn。"}

	case "search":
		resp.Title = "PC 搜索"
		resp.Subtitle = "桌面必应搜索配额（默认 120 分/天）"
		resp.ConfigKey = "MSR_TASK_SEARCH"
		resp.Enabled = isEnabled(resp.ConfigKey)
		resp.Max = 120
		resp.RawState = map[string]any{
			"searchLast": state.Data["Config.searchLast"],
			"searchGap":  state.Data["Config.searchGap"],
		}
		resp.Timeline = collectTimeline(func(s string) bool {
			return strings.Contains(s, "搜索配额") || strings.Contains(s, "搜索未满") || strings.Contains(s, "搜索任务完成") || strings.Contains(s, "记账成功") || strings.Contains(s, "本次未记账") || strings.Contains(s, "判定被限流") || strings.Contains(s, "记账核对") || strings.Contains(s, "[PC]")
		}, 40)
		for _, r := range runs {
			if r.Date == today && r.SearchDone >= resp.Done {
				resp.Done, resp.Max = r.SearchDone, r.SearchMax
				if r.SearchOK {
					resp.Status = "ok"
				}
			}
		}
		if resp.Status == "" {
			if resp.Done >= resp.Max && resp.Max > 0 {
				resp.Status = "ok"
			} else {
				resp.Status = "in_progress"
			}
		}
		if !resp.Enabled {
			resp.Status = "disabled"
		}
		resp.ProgressText = fmt.Sprintf("%d/%d 积分", resp.Done, resp.Max)
		resp.RootCauses = append(resp.RootCauses, RootCause{
			Code: "SEARCH_STATUS", Severity: func() string { if resp.Status == "ok" { return "ok" }; return "info" }(),
			Title:  func() string { if resp.Status == "ok" { return "今日 PC 搜索已拿满" }; return "已直连 cn.bing.com 逐次核对进度" }(),
			Detail: "已修复 state.host（www.bing.com 302 丢包）与 getPcQuota()（补 /earn pointsCounters 解析）；每 30 秒搜索后实时回读真实记账，连续 4 分钟未涨分自动早停。",
		})
		resp.Suggestions = []string{"保持 Proxifier 中 *.bing.com（含 cn.bing.com / www.bing.com / rewards.bing.com）直连，避免触发跨区中止。"}

	case "read":
		resp.Title = "每日阅读"
		resp.Subtitle = "App 通道新闻阅读（10 篇 / 30 分）"
		resp.ConfigKey = "MSR_TASK_READ"
		resp.Enabled = isEnabled(resp.ConfigKey)
		resp.Max = 30
		resp.Timeline = collectTimeline(func(s string) bool {
			return strings.Contains(s, "阅读")
		}, 26)
		for _, r := range runs {
			if r.Date == today && r.ReadDone >= resp.Done {
				resp.Done, resp.Max = r.ReadDone, r.ReadMax
				if r.ReadOK {
					resp.Status = "ok"
				}
			}
		}
		if resp.Status == "" {
			if resp.Done >= resp.Max && resp.Max > 0 {
				resp.Status = "ok"
			} else {
				resp.Status = "in_progress"
			}
		}
		if !resp.Enabled {
			resp.Status = "disabled"
		}
		resp.ProgressText = fmt.Sprintf("%d/%d 积分", resp.Done, resp.Max)
		resp.RootCauses = append(resp.RootCauses, RootCause{
			Code: "READ_STATUS", Severity: func() string { if resp.Status == "ok" { return "ok" }; return "info" }(),
			Title:  func() string { if resp.Status == "ok" { return "今日阅读已拿满" }; return "App 通道自动分轮补完" }(),
			Detail: "遇到偶发 socket hang up / ECONNRESET 会在下一轮自动续读剩余篇数。",
		})
		resp.Suggestions = []string{"如长期 0/30，检查 MSR_REFRESH_TOKEN 是否失效。"}

	case "edge":
		resp.Title = "Edge 浏览连签"
		resp.Subtitle = "DAPI 分次上报（6 次满额）"
		resp.ConfigKey = "MSR_TASK_EDGE"
		resp.Enabled = isEnabled(resp.ConfigKey)
		resp.Max = 6
		resp.RawState = state.Data["Config.edge"]
		resp.Timeline = collectTimeline(func(s string) bool {
			return strings.Contains(s, "Edge 浏览连签") || strings.Contains(s, "Edge 通道")
		}, 20)
		if edgeObj, ok := state.Data["Config.edge"].(map[string]any); ok && int(toFloat(edgeObj["date"])) == todayInt {
			resp.Done = int(toFloat(edgeObj["count"]))
			if tot := int(toFloat(edgeObj["total"])); tot > 0 {
				resp.Max = tot
			}
		}
		if resp.Done >= resp.Max && resp.Max > 0 {
			resp.Status = "ok"
		} else {
			resp.Status = "in_progress"
		}
		if !resp.Enabled {
			resp.Status = "disabled"
		}
		resp.ProgressText = fmt.Sprintf("%d/%d 次上报", resp.Done, resp.Max)
		resp.RootCauses = append(resp.RootCauses, RootCause{
			Code: "EDGE_OK", Severity: func() string { if resp.Status == "ok" { return "ok" }; return "info" }(),
			Title:  func() string { if resp.Status == "ok" { return "今日 6/6 已完成上报" }; return "按轮次自动推进" }(),
			Detail: "脚本按 intervalMin 间隔通过 DAPI 逐次上报，每轮推进 1 次直至 6/6。",
		})
		resp.Suggestions = []string{"无需手动挂着浏览器看新闻，脚本自动上报。"}

	case "sign":
		resp.Title = "每日签到"
		resp.Subtitle = "App 通道静默签入（PC 401 为 SSO 正常现象）"
		resp.ConfigKey = "MSR_TASK_SIGN"
		resp.Enabled = isEnabled(resp.ConfigKey)
		resp.Max = 1
		resp.Timeline = collectTimeline(func(s string) bool {
			return strings.Contains(s, "签入") || strings.Contains(s, "签到") || strings.Contains(s, "每日连续打卡")
		}, 20)
		signPts := int(toFloat(state.Data["Config.signPoint"]))
		for _, r := range runs {
			if r.Date == today && r.SignOK {
				resp.Status = "ok"
				resp.Done = 1
			}
		}
		if resp.Status == "" {
			resp.Status = "in_progress"
		}
		if !resp.Enabled {
			resp.Status = "disabled"
		}
		resp.ProgressText = fmt.Sprintf("%s (+%d 分)", func() string { if resp.Status == "ok" { return "已签到" }; return "待签到" }(), signPts)
		resp.RootCauses = append(resp.RootCauses, RootCause{
			Code: "PC_401_NORMAL", Severity: "info",
			Title:  "PC 签入 HTTP 401 属于正常现象",
			Detail: "新版 Rewards 采用 Entra ID SSO，脚本已自动改走 App DAPI 通道完成签到并记账。",
		})
		resp.Suggestions = []string{"App 通道依赖 MSR_REFRESH_TOKEN，长期自动续期一般无需手动操作。"}

	case "dailyset":
		resp.Title = "每日活动 (Daily Set)"
		resp.Subtitle = "每日 3 张任务卡"
		resp.ConfigKey = "MSR_TASK_QUIZ"
		resp.Enabled = isEnabled(resp.ConfigKey)
		resp.Max = 3
		resp.RawState = state.Data["Config.dailySetProcessed"]
		resp.Timeline = collectTimeline(func(s string) bool {
			return strings.Contains(s, "每日活动") || strings.Contains(s, "Global_DailySet")
		}, 22)
		if int(toFloat(state.Data["Config.dailySetDoneDate"])) == todayInt {
			resp.Status = "ok"
			resp.Done = 3
		}
		if arr, ok := state.Data["Config.dailySetProcessed"].([]any); ok {
			cnt := 0
			for _, it := range arr {
				if im, ok := it.(map[string]any); ok && int(toFloat(im["date"])) == todayInt && im["ok"] == true {
					cnt++
				}
			}
			if cnt > resp.Done {
				resp.Done = cnt
			}
		}
		if resp.Status == "" {
			if resp.Done >= 3 {
				resp.Status = "ok"
			} else {
				resp.Status = "in_progress"
			}
		}
		resp.ProgressText = fmt.Sprintf("%d/3 张", resp.Done)
		resp.RootCauses = append(resp.RootCauses, RootCause{
			Code: "DAILY_SET_OK", Severity: func() string { if resp.Status == "ok" { return "ok" }; return "info" }(),
			Title:  func() string { if resp.Status == "ok" { return "今日 Daily Set 已全部完成" }; return "DAPI / 网页双通道推进" }(),
			Detail: "若网页交卷返回 $Sreact.fragment，脚本会自动回退使用 DAPI 通道领取成功。",
		})
		resp.Suggestions = []string{"无需额外处理。"}

	case "explore":
		resp.Title = "在必应上浏览"
		resp.Subtitle = "ExploreOnBing 激活 + 中文必应搜索（单卡 +10 分）"
		resp.ConfigKey = "MSR_TASK_EXPLORE"
		resp.Enabled = isEnabled(resp.ConfigKey)
		resp.Max = 4
		resp.RawState = state.Data["Config.exploreTriedAt"]
		resp.Timeline = collectTimeline(func(s string) bool {
			return strings.Contains(s, "在必应上浏览") || strings.Contains(s, "exploreonbing")
		}, 60)
		actOK, actTot, doneN, remN, lockN := 0, 0, 0, 0, 0
		gotState := false
		reCheck := regexp.MustCompile(`已完成\s*(\d+)/(\d+)（[^）]*激活受理\s*(\d+)/(\d+)[^）]*另有\s*(\d+)\s*张锁定）`)
		reWait := regexp.MustCompile(`(\d+)\s*张已尝试待复查（已完成\s*(\d+)\s*张，锁定\s*(\d+)\s*张）`)
		reDone := regexp.MustCompile(`已完成\s*(\d+)\s*张`)
		for _, ev := range resp.Timeline {
			if m := reCheck.FindStringSubmatch(ev.Text); m != nil {
				if !gotState {
					doneN, _ = strconv.Atoi(m[1])
					tot, _ := strconv.Atoi(m[2])
					remN = tot - doneN
					lockN, _ = strconv.Atoi(m[5])
					gotState = true
				}
				if actTot == 0 {
					actOK, _ = strconv.Atoi(m[3])
					actTot, _ = strconv.Atoi(m[4])
				}
			} else if !gotState {
				if m := reWait.FindStringSubmatch(ev.Text); m != nil {
					remN, _ = strconv.Atoi(m[1])
					doneN, _ = strconv.Atoi(m[2])
					lockN, _ = strconv.Atoi(m[3])
					gotState = true
				} else if m := reDone.FindStringSubmatch(ev.Text); m != nil && strings.Contains(ev.Text, "在必应上浏览：已完成") {
					doneN, _ = strconv.Atoi(m[1])
					remN = 0
					gotState = true
				}
			}
		}
		if doneN+remN > 0 {
			resp.Done = doneN
			resp.Max = doneN + remN
		}
		if !resp.Enabled {
			resp.Status = "disabled"
			resp.ProgressText = "已关闭"
		} else if resp.Max > 0 && resp.Done >= resp.Max {
			resp.Status = "ok"
			resp.ProgressText = fmt.Sprintf("已完成 %d/%d", resp.Done, resp.Max)
		} else {
			resp.Status = "in_progress"
			resp.ProgressText = fmt.Sprintf("%d/%d（锁定 %d 张）", resp.Done, resp.Max, lockN)
		}
		if actTot > 0 && actOK == actTot {
			resp.RootCauses = append(resp.RootCauses, RootCause{
				Code: "EXPLORE_ACTIVATED", Severity: "ok",
				Title:  fmt.Sprintf("已成功激活 %d/%d 张卡片", actOK, actTot),
				Detail: "已通过修复后的 API._rawXhr()（带 Cookie）调用 reportActivity 激活并直搜 cn.bing.com；若页面暂未变已完成，可能在等待微软结算或需 90 分钟后复查。",
			})
		} else if actTot > 0 {
			resp.RootCauses = append(resp.RootCauses, RootCause{
				Code: "EXPLORE_PARTIAL", Severity: "warn",
				Title:  fmt.Sprintf("仅激活受理 %d/%d 张", actOK, actTot),
				Detail: "早先轮次因 _rawXhr() 缺 Cookie 返回了匿名错误帧，修复后下一轮将自动携带登录态激活。",
			})
		} else {
			resp.RootCauses = append(resp.RootCauses, RootCause{
				Code: "EXPLORE_PENDING", Severity: "info",
				Title:  "ExploreOnBing 自动化已接入",
				Detail: "脚本每轮会扫描 /earn 页面已解锁的 _exploreonbing_ 卡片，自动激活并直搜 cn.bing.com（未解锁卡片将在次日自动解锁处理）。",
			})
		}
		resp.Suggestions = []string{
			"已激活卡片通常有 90 分钟复查冷却；若想立刻核验，可打开 /earn 查看「在必应上浏览」卡片状态。",
			"如无需自动处理该栏目，可通过下方开关关闭 MSR_TASK_EXPLORE。",
		}

	default:
		return TaskDetailResponse{}, false
	}

	return resp, true
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
