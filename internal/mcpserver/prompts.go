package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func registerPrompts(s *mcp.Server) {
	s.AddPrompt(&mcp.Prompt{
		Name:        "taiwan_weather_briefing",
		Title:       "Taiwan Weather Briefing",
		Description: "Generate a concise Traditional Chinese weather briefing combining forecast, current station observations, and active warnings.",
		Arguments: []*mcp.PromptArgument{
			{
				Name:        "location",
				Description: "Taiwan county, city, or township name (e.g. 臺北市大安區, 宜蘭縣)",
				Required:    true,
			},
			{
				Name:        "days",
				Description: "Forecast horizon: 3d (default) or 7d",
				Required:    false,
			},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		location := strings.TrimSpace(req.Params.Arguments["location"])
		if location == "" {
			location = "臺北市"
		}
		days := strings.TrimSpace(req.Params.Arguments["days"])
		if days == "" {
			days = "3d"
		}

		msg := fmt.Sprintf(
			"請使用 CWA 氣象工具整理「%s」的完整天氣簡報（預報範圍：%s）：\n"+
				"1. 先查詢有效天氣警特報（cwa_get_weather_warnings）。\n"+
				"2. 查詢 36 小時預報（cwa_get_36h_forecast）或鄉鎮預報（cwa_get_township_forecast）。\n"+
				"3. 查詢鄰近測站即時氣象觀測（cwa_get_station_weather）。\n"+
				"請以繁體中文分項整理：目前天氣、溫度區間、降雨機率、有效特報，以及穿著與攜帶雨具建議。",
			location, days,
		)
		return singleUserPrompt("Taiwan weather briefing workflow", msg), nil
	})

	s.AddPrompt(&mcp.Prompt{
		Name:        "typhoon_impact_check",
		Title:       "Typhoon Impact Assessment",
		Description: "Assess active typhoon warnings, cyclone tracks, and related heavy rain/strong wind advisories for a county.",
		Arguments: []*mcp.PromptArgument{
			{
				Name:        "county",
				Description: "Taiwan county/city name to assess (e.g. 花蓮縣, 臺北市)",
				Required:    false,
			},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		county := strings.TrimSpace(req.Params.Arguments["county"])
		scope := "全臺灣"
		if county != "" {
			scope = county
		}

		msg := fmt.Sprintf(
			"請評估目前颱風對「%s」的影響：\n"+
				"1. 呼叫 cwa_get_typhoon_info 取得最新颱風警報與熱帶氣旋路徑。\n"+
				"2. 呼叫 cwa_get_weather_warnings 與 cwa_get_weather_advisories（heavy_rain、strong_wind）確認警戒區域。\n"+
				"3. 說明目前是否有發布海上或陸上颱風警報、預計影響最劇烈時段與防颱注意事項；若目前無活躍颱風，請明確回覆。",
			scope,
		)
		return singleUserPrompt("Typhoon impact assessment workflow", msg), nil
	})

	s.AddPrompt(&mcp.Prompt{
		Name:        "recent_earthquake_summary",
		Title:       "Recent Earthquake Summary",
		Description: "Summarize recent significant and small-area felt earthquakes in Taiwan with epicenter, magnitude, depth, and max intensity.",
		Arguments: []*mcp.PromptArgument{
			{
				Name:        "hours",
				Description: "Lookback window in hours (e.g. 24, 72)",
				Required:    false,
			},
			{
				Name:        "area",
				Description: "Optional county/area name to filter (e.g. 花蓮縣, 宜蘭縣)",
				Required:    false,
			},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		hours := strings.TrimSpace(req.Params.Arguments["hours"])
		if hours == "" {
			hours = "24"
		}
		area := strings.TrimSpace(req.Params.Arguments["area"])
		areaClause := "全臺"
		if area != "" {
			areaClause = area
		}

		msg := fmt.Sprintf(
			"請彙整近 %s 小時內「%s」的有感地震報告：\n"+
				"1. 分別呼叫 cwa_get_earthquakes（scope=significant 與 scope=small_area）。\n"+
				"2. 視需要檢查 cwa_get_tsunami_info 確認有無海嘯威脅。\n"+
				"3. 以時間由新到舊條列：發生時間、震央位置、芮氏規模、震源深度與各地最大震度。",
			hours, areaClause,
		)
		return singleUserPrompt("Recent Taiwan earthquake summary workflow", msg), nil
	})

	s.AddPrompt(&mcp.Prompt{
		Name:        "outdoor_activity_plan",
		Title:       "Outdoor Activity Weather Plan",
		Description: "Evaluate weather suitability for an outdoor trip in Taiwan using township forecast, sunrise/sunset, health indices, and optional tide data.",
		Arguments: []*mcp.PromptArgument{
			{
				Name:        "county",
				Description: "Taiwan county/city name (e.g. 嘉義縣, 臺東縣)",
				Required:    true,
			},
			{
				Name:        "town",
				Description: "Optional township/district name (e.g. 阿里山鄉, 成功鎮)",
				Required:    false,
			},
			{
				Name:        "date",
				Description: "Target date in yyyy-MM-dd format",
				Required:    false,
			},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		county := strings.TrimSpace(req.Params.Arguments["county"])
		if county == "" {
			county = "臺北市"
		}
		town := strings.TrimSpace(req.Params.Arguments["town"])
		date := strings.TrimSpace(req.Params.Arguments["date"])

		target := county
		if town != "" {
			target = county + town
		}
		dateNote := "近期"
		if date != "" {
			dateNote = date
		}

		msg := fmt.Sprintf(
			"請協助評估 %s 前往「%s」進行戶外活動的天氣風險：\n"+
				"1. 查詢鄉鎮預報（cwa_get_township_forecast）與有效警特報（cwa_get_weather_warnings）。\n"+
				"2. 若有啟用對應工具，一併查詢日出日沒時刻（cwa_get_astronomy_times）、紫外線（cwa_get_uv_index）、健康氣象指數（cwa_get_health_weather）及沿海潮汐預報（cwa_get_tide_forecast）。\n"+
				"3. 提供出發時段建議、裝備/防曬/保暖提醒與潛在天氣風險。",
			dateNote, target,
		)
		return singleUserPrompt("Outdoor activity weather risk assessment workflow", msg), nil
	})
}

func singleUserPrompt(description, text string) *mcp.GetPromptResult {
	return &mcp.GetPromptResult{
		Description: description,
		Messages: []*mcp.PromptMessage{
			{
				Role:    "user",
				Content: &mcp.TextContent{Text: text},
			},
		},
	}
}
