package cwaadapter

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	cwa "github.com/minchao/go-cwa"
)

// CountyDataset describes one of Taiwan's 22 counties/cities and its township forecast dataset IDs.
type CountyDataset struct {
	Name          string `json:"name"`
	Dataset3DayID string `json:"dataset_3day_id"`
	Dataset7DayID string `json:"dataset_7day_id"`
}

// DatasetCatalogEntry describes an implemented CWA Open Data endpoint.
type DatasetCatalogEntry struct {
	DataID      string `json:"data_id"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Tool        string `json:"tool"`
}

// Default3DayTownshipElements are the default Chinese WeatherElement names for 3-day township forecasts.
var Default3DayTownshipElements = []string{
	"溫度",
	"體感溫度",
	"3小時降雨機率",
	"天氣現象",
	"天氣預報綜合描述",
}

// Default7DayTownshipElements are the default Chinese WeatherElement names for 7-day township forecasts.
var Default7DayTownshipElements = []string{
	"最高溫度",
	"最低溫度",
	"12小時降雨機率",
	"天氣現象",
	"天氣預報綜合描述",
}

// TaiwanCounties lists all 22 official Taiwan counties/cities and their F-D0047 dataset IDs.
var TaiwanCounties = []CountyDataset{
	{Name: "基隆市", Dataset3DayID: cwa.FTW3DayKeelungCity, Dataset7DayID: cwa.FTW7DayKeelungCity},
	{Name: "臺北市", Dataset3DayID: cwa.FTW3DayTaipeiCity, Dataset7DayID: cwa.FTW7DayTaipeiCity},
	{Name: "新北市", Dataset3DayID: cwa.FTW3DayNewTaipeiCity, Dataset7DayID: cwa.FTW7DayNewTaipeiCity},
	{Name: "桃園市", Dataset3DayID: cwa.FTW3DayTaoyuanCity, Dataset7DayID: cwa.FTW7DayTaoyuanCity},
	{Name: "新竹市", Dataset3DayID: cwa.FTW3DayHsinchuCity, Dataset7DayID: cwa.FTW7DayHsinchuCity},
	{Name: "新竹縣", Dataset3DayID: cwa.FTW3DayHsinchuCounty, Dataset7DayID: cwa.FTW7DayHsinchuCounty},
	{Name: "苗栗縣", Dataset3DayID: cwa.FTW3DayMiaoliCounty, Dataset7DayID: cwa.FTW7DayMiaoliCounty},
	{Name: "臺中市", Dataset3DayID: cwa.FTW3DayTaichungCity, Dataset7DayID: cwa.FTW7DayTaichungCity},
	{Name: "彰化縣", Dataset3DayID: cwa.FTW3DayChanghuaCounty, Dataset7DayID: cwa.FTW7DayChanghuaCounty},
	{Name: "南投縣", Dataset3DayID: cwa.FTW3DayNantouCounty, Dataset7DayID: cwa.FTW7DayNantouCounty},
	{Name: "雲林縣", Dataset3DayID: cwa.FTW3DayYunlinCounty, Dataset7DayID: cwa.FTW7DayYunlinCounty},
	{Name: "嘉義市", Dataset3DayID: cwa.FTW3DayChiayiCity, Dataset7DayID: cwa.FTW7DayChiayiCity},
	{Name: "嘉義縣", Dataset3DayID: cwa.FTW3DayChiayiCounty, Dataset7DayID: cwa.FTW7DayChiayiCounty},
	{Name: "臺南市", Dataset3DayID: cwa.FTW3DayTainanCity, Dataset7DayID: cwa.FTW7DayTainanCity},
	{Name: "高雄市", Dataset3DayID: cwa.FTW3DayKaohsiungCity, Dataset7DayID: cwa.FTW7DayKaohsiungCity},
	{Name: "屏東縣", Dataset3DayID: cwa.FTW3DayPingtungCounty, Dataset7DayID: cwa.FTW7DayPingtungCounty},
	{Name: "宜蘭縣", Dataset3DayID: cwa.FTW3DayYilanCounty, Dataset7DayID: cwa.FTW7DayYilanCounty},
	{Name: "花蓮縣", Dataset3DayID: cwa.FTW3DayHualienCounty, Dataset7DayID: cwa.FTW7DayHualienCounty},
	{Name: "臺東縣", Dataset3DayID: cwa.FTW3DayTaitungCounty, Dataset7DayID: cwa.FTW7DayTaitungCounty},
	{Name: "澎湖縣", Dataset3DayID: cwa.FTW3DayPenghuCounty, Dataset7DayID: cwa.FTW7DayPenghuCounty},
	{Name: "金門縣", Dataset3DayID: cwa.FTW3DayKinmenCounty, Dataset7DayID: cwa.FTW7DayKinmenCounty},
	{Name: "連江縣", Dataset3DayID: cwa.FTW3DayLienchiangCounty, Dataset7DayID: cwa.FTW7DayLienchiangCounty},
}

// ambiguousCountyAliases lists shorthand names that correspond to multiple official counties/cities
// and must not be guessed silently.
var ambiguousCountyAliases = map[string][]string{
	"新竹":      {"新竹市", "新竹縣"},
	"hsinchu": {"新竹市", "新竹縣"},
	"嘉義":      {"嘉義市", "嘉義縣"},
	"chiayi":  {"嘉義市", "嘉義縣"},
}

var countyAliases = map[string]string{
	"基隆":                "基隆市",
	"基隆市":               "基隆市",
	"臺北":                "臺北市",
	"臺北市":               "臺北市",
	"台北":                "臺北市",
	"台北市":               "臺北市",
	"新北":                "新北市",
	"新北市":               "新北市",
	"臺北縣":               "新北市",
	"台北縣":               "新北市",
	"桃園":                "桃園市",
	"桃園市":               "桃園市",
	"桃園縣":               "桃園市",
	"新竹市":               "新竹市",
	"新竹縣":               "新竹縣",
	"苗栗":                "苗栗縣",
	"苗栗縣":               "苗栗縣",
	"臺中":                "臺中市",
	"臺中市":               "臺中市",
	"台中":                "臺中市",
	"台中市":               "臺中市",
	"臺中縣":               "臺中市",
	"台中縣":               "臺中市",
	"彰化":                "彰化縣",
	"彰化縣":               "彰化縣",
	"南投":                "南投縣",
	"南投縣":               "南投縣",
	"雲林":                "雲林縣",
	"雲林縣":               "雲林縣",
	"嘉義市":               "嘉義市",
	"嘉義縣":               "嘉義縣",
	"臺南":                "臺南市",
	"臺南市":               "臺南市",
	"台南":                "臺南市",
	"台南市":               "臺南市",
	"臺南縣":               "臺南市",
	"台南縣":               "臺南市",
	"高雄":                "高雄市",
	"高雄市":               "高雄市",
	"高雄縣":               "高雄市",
	"屏東":                "屏東縣",
	"屏東縣":               "屏東縣",
	"宜蘭":                "宜蘭縣",
	"宜蘭縣":               "宜蘭縣",
	"花蓮":                "花蓮縣",
	"花蓮縣":               "花蓮縣",
	"臺東":                "臺東縣",
	"臺東市":               "臺東縣",
	"臺東縣":               "臺東縣",
	"台東":                "臺東縣",
	"台東市":               "臺東縣",
	"台東縣":               "臺東縣",
	"澎湖":                "澎湖縣",
	"澎湖縣":               "澎湖縣",
	"金門":                "金門縣",
	"金門縣":               "金門縣",
	"連江":                "連江縣",
	"連江縣":               "連江縣",
	"馬祖":                "連江縣",
	"taipei":            "臺北市",
	"taipei city":       "臺北市",
	"new taipei":        "新北市",
	"new taipei city":   "新北市",
	"keelung":           "基隆市",
	"keelung city":      "基隆市",
	"taoyuan":           "桃園市",
	"taoyuan city":      "桃園市",
	"hsinchu city":      "新竹市",
	"hsinchu county":    "新竹縣",
	"miaoli":            "苗栗縣",
	"miaoli county":     "苗栗縣",
	"taichung":          "臺中市",
	"taichung city":     "臺中市",
	"changhua":          "彰化縣",
	"changhua county":   "彰化縣",
	"nantou":            "南投縣",
	"nantou county":     "南投縣",
	"yunlin":            "雲林縣",
	"yunlin county":     "雲林縣",
	"chiayi city":       "嘉義市",
	"chiayi county":     "嘉義縣",
	"tainan":            "臺南市",
	"tainan city":       "臺南市",
	"kaohsiung":         "高雄市",
	"kaohsiung city":    "高雄市",
	"pingtung":          "屏東縣",
	"pingtung county":   "屏東縣",
	"yilan":             "宜蘭縣",
	"yilan county":      "宜蘭縣",
	"hualien":           "花蓮縣",
	"hualien county":    "花蓮縣",
	"taitung":           "臺東縣",
	"taitung county":    "臺東縣",
	"penghu":            "澎湖縣",
	"penghu county":     "澎湖縣",
	"kinmen":            "金門縣",
	"kinmen county":     "金門縣",
	"matsu":             "連江縣",
	"lienchiang":        "連江縣",
	"lienchiang county": "連江縣",
}

// warningZoneToCounties maps CWA warning regional zone names (used in W-C0033-002)
// back to standard county/city names.
var warningZoneToCounties = map[string][]string{
	"基隆北海岸": {"基隆市", "新北市"},
	"恆春半島":  {"屏東縣"},
	"蘭嶼綠島":  {"臺東縣"},
	"綠島蘭嶼":  {"臺東縣"},
	"大臺北":   {"臺北市", "新北市"},
	"大台北":   {"臺北市", "新北市"},
}

func allCanonicalCountyNames() []string {
	names := make([]string, 0, len(TaiwanCounties))
	for _, c := range TaiwanCounties {
		names = append(names, c.Name)
	}
	return names
}

// ResolveCounty strictly resolves a user-supplied Taiwan county/city name into one of the
// 22 canonical CWA names. Empty input returns ("", nil). Ambiguous aliases (such as 新竹, 嘉義)
// and unrecognized names return an actionable error listing valid candidates.
func ResolveCounty(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", nil
	}
	lower := strings.ToLower(trimmed)
	replaced := strings.ReplaceAll(trimmed, "台", "臺")

	if candidates, ok := ambiguousCountyAliases[trimmed]; ok {
		return "", fmt.Errorf("ambiguous county name %q: please specify one of %s", trimmed, strings.Join(candidates, ", "))
	}
	if candidates, ok := ambiguousCountyAliases[lower]; ok {
		return "", fmt.Errorf("ambiguous county name %q: please specify one of %s", trimmed, strings.Join(candidates, ", "))
	}

	if canonical, ok := countyAliases[trimmed]; ok {
		return canonical, nil
	}
	if canonical, ok := countyAliases[lower]; ok {
		return canonical, nil
	}
	if canonical, ok := countyAliases[replaced]; ok {
		return canonical, nil
	}

	return "", fmt.Errorf("unknown county/city %q: must be one of the 22 Taiwan counties/cities (%s)", trimmed, strings.Join(allCanonicalCountyNames(), ", "))
}

// ResolveCounties strictly resolves and deduplicates a slice of user-supplied county/city names.
func ResolveCounties(names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		norm, err := ResolveCounty(n)
		if err != nil {
			return nil, err
		}
		if norm != "" && !slices.Contains(out, norm) {
			out = append(out, norm)
		}
	}
	return out, nil
}

// NormalizeCounty converts common Taiwan county/city names (including 台->臺 and aliases)
// into CWA's canonical Traditional Chinese name. Unknown inputs still have 台 replaced with 臺.
// Use ResolveCounty for validating user-supplied tool inputs.
func NormalizeCounty(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return ""
	}
	if canonical, ok := countyAliases[trimmed]; ok {
		return canonical
	}
	if canonical, ok := countyAliases[strings.ToLower(trimmed)]; ok {
		return canonical
	}
	replaced := strings.ReplaceAll(trimmed, "台", "臺")
	if canonical, ok := countyAliases[replaced]; ok {
		return canonical
	}
	return replaced
}

// NormalizeCounties normalizes and deduplicates a slice of county/city names.
func NormalizeCounties(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		norm := NormalizeCounty(n)
		if norm != "" && !slices.Contains(out, norm) {
			out = append(out, norm)
		}
	}
	return out
}

// NormalizePlaceName replaces simplified/variant 台 with CWA's standard 臺 for general place/town/tide names.
func NormalizePlaceName(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return ""
	}
	return strings.ReplaceAll(trimmed, "台", "臺")
}

// NormalizePlaceNames normalizes and deduplicates a slice of place names.
func NormalizePlaceNames(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		norm := NormalizePlaceName(n)
		if norm != "" && !slices.Contains(out, norm) {
			out = append(out, norm)
		}
	}
	return out
}

// warningAreaMatchesCounty checks whether a W-C0033-002 affectedArea name matches a canonical county.
func warningAreaMatchesCounty(areaName, canonicalCounty string) bool {
	normArea := NormalizePlaceName(areaName)
	if normArea == canonicalCounty || NormalizeCounty(normArea) == canonicalCounty {
		return true
	}
	if strings.Contains(normArea, canonicalCounty) {
		return true
	}
	for zone, counties := range warningZoneToCounties {
		if strings.Contains(normArea, zone) && slices.Contains(counties, canonicalCounty) {
			return true
		}
	}
	return false
}

var (
	knownDatasetIDsOnce sync.Once
	knownDatasetIDsMap  map[string]bool
)

// IsKnownDatasetID reports whether dataID is in the whitelist of 82 CWA datasets supported by go-cwa.
func IsKnownDatasetID(dataID string) bool {
	knownDatasetIDsOnce.Do(func() {
		catalog := DatasetCatalog()
		knownDatasetIDsMap = make(map[string]bool, len(catalog))
		for _, entry := range catalog {
			knownDatasetIDsMap[strings.ToUpper(entry.DataID)] = true
		}
	})
	return knownDatasetIDsMap[strings.ToUpper(strings.TrimSpace(dataID))]
}

// DatasetCatalog returns the catalog of all 82 CWA Open Data endpoints implemented by go-cwa.
func DatasetCatalog() []DatasetCatalogEntry {
	entries := []DatasetCatalogEntry{
		{DataID: cwa.F36HW, Category: "預報", Description: "一般天氣預報 - 今明 36 小時天氣預報", Tool: "cwa_get_36h_forecast"},
		{DataID: cwa.FTW3DayTaiwan, Category: "預報", Description: "鄉鎮天氣預報 - 全臺灣各縣市未來 3 天預報資料", Tool: "cwa_get_township_forecast"},
		{DataID: cwa.FTW7DayTaiwan, Category: "預報", Description: "鄉鎮天氣預報 - 全臺灣各縣市未來 1 週預報資料", Tool: "cwa_get_township_forecast"},
		{DataID: cwa.FTWTaiwan, Category: "預報", Description: "鄉鎮天氣預報 - 全臺灣各鄉鎮市區預報資料（支援 1~5 個縣市資料集）", Tool: "cwa_get_township_forecast"},
		{DataID: cwa.Tide1MonthID, Category: "預報", Description: "潮汐預報 - 未來 1 個月潮汐預報", Tool: "cwa_get_tide_forecast"},
		{DataID: cwa.StationObsWeatherID, Category: "觀測", Description: "自動氣象站 - 氣象觀測資料", Tool: "cwa_get_station_weather"},
		{DataID: cwa.StationObsRainfallID, Category: "觀測", Description: "自動雨量站 - 雨量觀測資料", Tool: "cwa_get_station_rainfall"},
		{DataID: cwa.StationObsSynopticID, Category: "觀測", Description: "氣象觀測站 - 10 分鐘綜觀氣象資料", Tool: "cwa_get_station_weather"},
		{DataID: cwa.StationObsUVIndexID, Category: "觀測", Description: "紫外線指數 - 每日紫外線指數最大值", Tool: "cwa_get_uv_index"},
		{DataID: cwa.StationObsOzoneID, Category: "觀測", Description: "臭氧總量觀測資料 - 台北站", Tool: "cwa_get_ozone"},
		{DataID: cwa.MarineObs48HourID, Category: "觀測", Description: "海象監測資料 - 48 小時浮標站與潮位站海況監測資料", Tool: "cwa_get_marine_observations"},
		{DataID: cwa.MarineObs30DayID, Category: "觀測", Description: "海象監測資料 - 30 天浮標站與潮位站海況監測資料", Tool: "cwa_get_marine_observations"},
		{DataID: cwa.WarningCountyID, Category: "天氣警特報", Description: "天氣特報 - 各別縣市地區目前之天氣警特報情形", Tool: "cwa_get_weather_warnings"},
		{DataID: cwa.WarningContentID, Category: "天氣警特報", Description: "天氣特報 - 各別天氣警特報之內容及所影響之區域", Tool: "cwa_get_weather_warnings"},
		{DataID: cwa.WarningHeavyRainID, Category: "天氣警特報", Description: "天氣特報 - 豪大雨特報", Tool: "cwa_get_weather_advisories"},
		{DataID: cwa.WarningLowTempID, Category: "天氣警特報", Description: "天氣特報 - 低溫特報", Tool: "cwa_get_weather_advisories"},
		{DataID: cwa.WarningHighTempID, Category: "天氣警特報", Description: "天氣特報 - 高溫資訊", Tool: "cwa_get_weather_advisories"},
		{DataID: cwa.WarningStrongWindID, Category: "天氣警特報", Description: "天氣特報 - 陸上強風特報", Tool: "cwa_get_weather_advisories"},
		{DataID: cwa.WarningDenseFogID, Category: "天氣警特報", Description: "天氣特報 - 濃霧特報", Tool: "cwa_get_weather_advisories"},
		{DataID: cwa.TyphoonWarningID, Category: "颱風", Description: "颱風消息與警報 - 颱風警報", Tool: "cwa_get_typhoon_info"},
		{DataID: cwa.TropicalCycloneTrackID, Category: "颱風", Description: "颱風消息與警報 - 熱帶氣旋路徑", Tool: "cwa_get_typhoon_info"},
		{DataID: cwa.TsunamiID, Category: "地震海嘯", Description: "海嘯資訊資料", Tool: "cwa_get_tsunami_info"},
		{DataID: cwa.EarthquakeSignificantID, Category: "地震海嘯", Description: "顯著有感地震報告（中文）", Tool: "cwa_get_earthquakes"},
		{DataID: cwa.EarthquakeSignificantENID, Category: "地震海嘯", Description: "顯著有感地震報告（英文）", Tool: "cwa_get_earthquakes"},
		{DataID: cwa.EarthquakeSmallAreaID, Category: "地震海嘯", Description: "小區域有感地震報告（中文）", Tool: "cwa_get_earthquakes"},
		{DataID: cwa.EarthquakeSmallAreaENID, Category: "地震海嘯", Description: "小區域有感地震報告（英文）", Tool: "cwa_get_earthquakes"},
		{DataID: cwa.Climate30DayObsID, Category: "氣候", Description: "30 天觀測資料 - 地面測站觀測資料", Tool: "cwa_get_climate_obs"},
		{DataID: cwa.ClimateDailyRainfallID, Category: "氣候", Description: "每日雨量 - 地面測站每日雨量資料", Tool: "cwa_get_climate_obs"},
		{DataID: cwa.ClimateMonthlyAvgID, Category: "氣候", Description: "月平均 - 地面測站氣候統計資料", Tool: "cwa_get_climate_monthly_avg"},
		{DataID: cwa.ClimateMannedStationsID, Category: "氣候", Description: "氣象測站基本資料 - 有人氣象測站基本資料", Tool: "cwa_search_stations"},
		{DataID: cwa.ClimateUnmannedStationsID, Category: "氣候", Description: "氣象測站基本資料 - 無人氣象測站基本資料", Tool: "cwa_search_stations"},
		{DataID: cwa.HealthColdInjury5DayID, Category: "健康氣象", Description: "冷傷害指數及警示 - 五日", Tool: "cwa_get_health_weather"},
		{DataID: cwa.HealthColdInjury72HourID, Category: "健康氣象", Description: "冷傷害指數及警示 - 未來 72 小時逐 3 小時", Tool: "cwa_get_health_weather"},
		{DataID: cwa.HealthTempDiff5DayID, Category: "健康氣象", Description: "溫差提醒指數及警示 - 五日", Tool: "cwa_get_health_weather"},
		{DataID: cwa.HealthTempDiff72HourID, Category: "健康氣象", Description: "溫差提醒指數及警示 - 未來 72 小時逐 3 小時", Tool: "cwa_get_health_weather"},
		{DataID: cwa.HealthHeatInjury5DayID, Category: "健康氣象", Description: "熱傷害指數及警示 - 五日逐 3 小時", Tool: "cwa_get_health_weather"},
		{DataID: cwa.SunriseSunsetID, Category: "天文", Description: "日出日沒時刻", Tool: "cwa_get_astronomy_times"},
		{DataID: cwa.MoonriseMoonsetID, Category: "天文", Description: "月出月沒時刻", Tool: "cwa_get_astronomy_times"},
	}

	// Append all 44 per-county 3-day and 1-week township forecast datasets.
	for _, county := range TaiwanCounties {
		entries = append(entries,
			DatasetCatalogEntry{
				DataID:      county.Dataset3DayID,
				Category:    "預報",
				Description: "鄉鎮天氣預報 - " + county.Name + "未來 3 天天氣預報",
				Tool:        "cwa_get_township_forecast",
			},
			DatasetCatalogEntry{
				DataID:      county.Dataset7DayID,
				Category:    "預報",
				Description: "鄉鎮天氣預報 - " + county.Name + "未來 1 週天氣預報",
				Tool:        "cwa_get_township_forecast",
			},
		)
	}

	return entries
}
