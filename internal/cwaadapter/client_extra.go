package cwaadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"

	cwa "github.com/minchao/go-cwa"
	"golang.org/x/sync/errgroup"
)

const (
	defaultDatastoreMaxBytes = 64 * 1024
	maxDatastoreMaxBytes     = 256 * 1024
)

var errDatastoreResponseTooLarge = errors.New("datastore response exceeds max_bytes limit")

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		return 0, errDatastoreResponseTooLarge
	}
	return l.buf.Write(p)
}

// --- 7. Marine & Tide ---

type TideForecastParams struct {
	Locations []string
	Dates     []string
	TimeFrom  string
	TimeTo    string
	Limit     int
}

func (c *Client) GetTideForecast(ctx context.Context, params TideForecastParams) (TideForecastOutput, error) {
	locations := NormalizePlaceNames(params.Locations)
	dates := trimSlice(params.Dates)
	limit := clampLimit(params.Limit, 7, 31)

	opts := &cwa.TideForecast1MonthOptions{
		LocationName: locations,
		Date:         dates,
		TimeFrom:     strings.TrimSpace(params.TimeFrom),
		TimeTo:       strings.TrimSpace(params.TimeTo),
		Sort:         []string{"Date"},
	}

	resp, err := cachedFetch(ctx, c, cacheKey(cwa.Tide1MonthID, opts), ttlForecast, func(ctx context.Context) (*cwa.TideForecast1MonthResponse, error) {
		res, _, err := c.cwa.TideForecasts.Get1MonthTide(ctx, opts)
		if err != nil {
			return nil, c.wrapFetchError("fetch tide forecast", cwa.Tide1MonthID, err)
		}
		if err := checkSuccess(cwa.Tide1MonthID, res.Success); err != nil {
			return nil, err
		}
		return res, nil
	})
	if err != nil {
		return TideForecastOutput{}, err
	}

	outLocs := make([]TideLocationSummary, 0, len(resp.Records.TideForecasts))
	for _, tf := range resp.Records.TideForecasts {
		days := make([]TideDailySummary, 0, len(tf.Location.TimePeriods.Daily))
		for _, d := range tf.Location.TimePeriods.Daily {
			events := make([]TideEventSummary, 0, len(d.Time))
			for _, t := range d.Time {
				ev := TideEventSummary{
					DateTime: t.DateTime,
					Tide:     t.Tide,
				}
				if t.TideHeights != nil {
					ev.AboveTWVDCM = t.TideHeights.AboveTWVD
					ev.AboveLocalMSLCM = t.TideHeights.AboveLocalMSL
				}
				events = append(events, ev)
			}
			sort.SliceStable(events, func(i, j int) bool {
				return events[i].DateTime < events[j].DateTime
			})
			days = append(days, TideDailySummary{
				Date:      d.Date,
				LunarDate: d.LunarDate,
				TideRange: d.TideRange,
				Events:    events,
			})
		}

		// Explicitly sort chronologically before applying day limit (CWA F-A0021-001 returns unordered dates).
		sort.SliceStable(days, func(i, j int) bool {
			return days[i].Date < days[j].Date
		})
		if len(days) > limit {
			days = days[:limit]
		}

		outLocs = append(outLocs, TideLocationSummary{
			LocationID:   tf.Location.LocationID,
			LocationName: tf.Location.LocationName,
			Latitude:     tf.Location.Latitude,
			Longitude:    tf.Location.Longitude,
			Days:         days,
		})
	}

	out := TideForecastOutput{
		DatasetID:   cwa.Tide1MonthID,
		RetrievedAt: c.retrievedAt(),
		Note:        resp.Records.Note,
		Count:       len(outLocs),
		Locations:   outLocs,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Locations) },
		func(n int) { out.Locations = out.Locations[:n]; out.Count = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; specify locations, dates, time_from/time_to, or a smaller limit."
		},
	)
	return out, nil
}

type MarineObservationsParams struct {
	Range      string // "48h" (default) or "30d"
	StationIDs []string
	TimeFrom   string
	TimeTo     string
	Limit      int
}

func (c *Client) GetMarineObservations(ctx context.Context, params MarineObservationsParams) (MarineObservationsOutput, error) {
	rng := strings.ToLower(strings.TrimSpace(params.Range))
	if rng == "" {
		rng = "48h"
	}

	var (
		dataID string
		fetch  func(context.Context, *cwa.MarineObsOptions) (*cwa.MarineObsResponse, *http.Response, error)
	)
	switch rng {
	case "48h":
		dataID = cwa.MarineObs48HourID
		fetch = c.cwa.StationObs.GetMarine48Hour
	case "30d":
		dataID = cwa.MarineObs30DayID
		fetch = c.cwa.StationObs.GetMarine30Day
	default:
		return MarineObservationsOutput{}, fmt.Errorf("invalid range %q: must be \"48h\" or \"30d\"", params.Range)
	}

	stationIDs := trimSlice(params.StationIDs)
	limit := clampLimit(params.Limit, 20, maxListLimit)
	opts := &cwa.MarineObsOptions{
		StationID: stationIDs,
		Sort:      "DataTime",
		TimeFrom:  strings.TrimSpace(params.TimeFrom),
		TimeTo:    strings.TrimSpace(params.TimeTo),
	}

	resp, err := cachedFetch(ctx, c, cacheKey(dataID, opts), ttlObs, func(ctx context.Context) (*cwa.MarineObsResponse, error) {
		res, _, err := fetch(ctx, opts)
		if err != nil {
			return nil, c.wrapFetchError("fetch marine observations", dataID, err)
		}
		if err := checkSuccess(dataID, res.Success); err != nil {
			return nil, err
		}
		return res, nil
	})
	if err != nil {
		return MarineObservationsOutput{}, err
	}

	stations := make([]MarineStationSummary, 0, len(resp.Records.SeaSurfaceObs.Location))
	for _, loc := range resp.Records.SeaSurfaceObs.Location {
		points := make([]MarineObsPoint, 0, len(loc.StationObsTimes.StationObsTime))
		for _, t := range loc.StationObsTimes.StationObsTime {
			pt := MarineObsPoint{
				DateTime:        t.DateTime,
				TideHeight:      parseMetricFloat(t.WeatherElements.TideHeight),
				SeaTemperatureC: parseMetricFloat(t.WeatherElements.SeaTemperature),
				AirTemperatureC: parseMetricFloat(t.WeatherElements.Temperature),
				WaveHeightM:     parseMetricFloat(t.WeatherElements.WaveHeight),
				WaveDirection:   cleanTextField(t.WeatherElements.WaveDirectionDescription),
				WavePeriodS:     parseMetricFloat(t.WeatherElements.WavePeriod),
			}
			if pt.WaveDirection == "" {
				pt.WaveDirection = cleanTextField(t.WeatherElements.WaveDirection)
			}
			if t.WeatherElements.PrimaryAnemometer != nil {
				pt.WindSpeedMPS = parseMetricFloat(t.WeatherElements.PrimaryAnemometer.WindSpeed)
				pt.WindDirection = cleanTextField(t.WeatherElements.PrimaryAnemometer.WindDirectionDescription)
				if pt.WindDirection == "" {
					pt.WindDirection = cleanTextField(t.WeatherElements.PrimaryAnemometer.WindDirection)
				}
			}
			points = append(points, pt)
		}
		sort.SliceStable(points, func(i, j int) bool {
			return points[i].DateTime > points[j].DateTime
		})
		if len(points) > limit {
			points = points[:limit]
		}
		stations = append(stations, MarineStationSummary{
			StationID:    loc.Station.StationID,
			Observations: points,
		})
	}

	out := MarineObservationsOutput{
		DatasetID:   dataID,
		Range:       rng,
		RetrievedAt: c.retrievedAt(),
		Count:       len(stations),
		Stations:    stations,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Stations) },
		func(n int) { out.Stations = out.Stations[:n]; out.Count = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; specify station_ids, time_from/time_to, or a smaller limit."
		},
	)
	return out, nil
}

// --- 8. Environment (UV & Ozone) ---

type UVIndexParams struct {
	County     string
	StationIDs []string
	Limit      int
}

func (c *Client) GetUVIndex(ctx context.Context, params UVIndexParams) (UVIndexOutput, error) {
	county, err := ResolveCounty(params.County)
	if err != nil {
		return UVIndexOutput{}, err
	}

	// Fetch UV index (O-A0005-001) and active manned station metadata (C-B0074-001) in parallel,
	// falling back to C-B0074-002 (unmanned) when any UV station ID is still missing.
	var (
		resp      *cwa.UVIndexResponse
		manned    []WeatherStationSummary
		mannedErr error
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		resp, err = cachedFetch(gctx, c, cwa.StationObsUVIndexID+":full", ttlObs, func(ctx context.Context) (*cwa.UVIndexResponse, error) {
			res, _, err := c.cwa.StationObs.GetUVIndex(ctx, nil)
			if err != nil {
				return nil, c.wrapFetchError("fetch UV index", cwa.StationObsUVIndexID, err)
			}
			if err := checkSuccess(cwa.StationObsUVIndexID, res.Success); err != nil {
				return nil, err
			}
			return res, nil
		})
		return err
	})
	g.Go(func() error {
		manned, mannedErr = c.GetActiveMannedStations(gctx)
		if mannedErr != nil && county != "" {
			return fmt.Errorf("cannot filter UV index by county %q: failed to load manned station metadata (%s): %w", county, cwa.ClimateMannedStationsID, mannedErr)
		}
		return nil
	})
	if err := g.Wait(); err != nil {
		return UVIndexOutput{}, err
	}

	stationLookup := make(map[string]WeatherStationSummary, len(manned))
	if mannedErr == nil {
		for _, st := range manned {
			stationLookup[st.StationID] = st
		}
	}

	stationIDs := trimSlice(params.StationIDs)

	hasUnmatched := false
	for _, loc := range resp.Records.WeatherElement.Location {
		if len(stationIDs) > 0 && !slices.ContainsFunc(stationIDs, func(id string) bool {
			return strings.EqualFold(id, loc.StationID)
		}) {
			continue
		}
		if _, ok := stationLookup[loc.StationID]; !ok {
			hasUnmatched = true
			break
		}
	}

	if hasUnmatched {
		unmanned, unmannedErr := c.GetActiveUnmannedStations(ctx)
		if unmannedErr != nil {
			if county != "" {
				return UVIndexOutput{}, fmt.Errorf("cannot filter UV index by county %q: failed to load unmanned station metadata (%s): %w", county, cwa.ClimateUnmannedStationsID, unmannedErr)
			}
		} else {
			for _, st := range unmanned {
				if _, exists := stationLookup[st.StationID]; !exists {
					stationLookup[st.StationID] = st
				}
			}
		}
	}

	limit := clampLimit(params.Limit, 30, maxListLimit)

	entries := make([]UVStationEntry, 0, len(resp.Records.WeatherElement.Location))
	for _, loc := range resp.Records.WeatherElement.Location {
		if len(stationIDs) > 0 && !slices.ContainsFunc(stationIDs, func(id string) bool {
			return strings.EqualFold(id, loc.StationID)
		}) {
			continue
		}
		entry := UVStationEntry{
			StationID: loc.StationID,
			UVIndex:   parseMetricFloat(loc.UVIndex),
		}
		if meta, ok := stationLookup[loc.StationID]; ok {
			entry.StationName = meta.StationName
			entry.County = meta.County
		}
		if county != "" && NormalizeCounty(entry.County) != county {
			continue
		}
		entries = append(entries, entry)
	}

	total := len(entries)
	truncated := false
	truncatedHint := ""
	if len(entries) > limit {
		entries = entries[:limit]
		truncated = true
		truncatedHint = "Results limited by limit parameter; narrow by county or station_ids."
	}

	out := UVIndexOutput{
		DatasetID:     cwa.StationObsUVIndexID,
		Date:          resp.Records.WeatherElement.Date,
		RetrievedAt:   c.retrievedAt(),
		Truncated:     truncated,
		TruncatedHint: truncatedHint,
		Total:         total,
		Returned:      len(entries),
		Stations:      entries,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Stations) },
		func(n int) { out.Stations = out.Stations[:n]; out.Returned = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; narrow by county, station_ids, or smaller limit."
		},
	)
	return out, nil
}

type OzoneParams struct {
	Elements  []string
	DataTimes []string
	Limit     int
}

func (c *Client) GetOzone(ctx context.Context, params OzoneParams) (OzoneOutput, error) {
	limit := clampLimit(params.Limit, 30, maxListLimit)
	opts := &cwa.OzoneOptions{
		ElementName: trimSlice(params.Elements),
		DataTime:    trimSlice(params.DataTimes),
		Sort:        "dataTime",
	}

	resp, err := cachedFetch(ctx, c, cacheKey(cwa.StationObsOzoneID, opts), ttlObs, func(ctx context.Context) (*cwa.OzoneResponse, error) {
		res, _, err := c.cwa.StationObs.GetOzone(ctx, opts)
		if err != nil {
			return nil, c.wrapFetchError("fetch ozone", cwa.StationObsOzoneID, err)
		}
		if err := checkSuccess(cwa.StationObsOzoneID, res.Success); err != nil {
			return nil, err
		}
		return res, nil
	})
	if err != nil {
		return OzoneOutput{}, err
	}

	series := make([]OzoneSeriesEntry, 0, len(resp.Records.Location.WeatherElement))
	for _, elem := range resp.Records.Location.WeatherElement {
		pts := append([]cwa.OzoneTime(nil), elem.Time...)
		sort.SliceStable(pts, func(i, j int) bool {
			return pts[i].Date > pts[j].Date
		})
		if len(pts) > limit {
			pts = pts[:limit]
		}
		series = append(series, OzoneSeriesEntry{
			ElementName: elem.ElementName,
			Points:      pts,
		})
	}

	out := OzoneOutput{
		DatasetID:   cwa.StationObsOzoneID,
		Description: resp.Records.DatasetInfo.DatasetDescription,
		StationName: resp.Records.Location.StationName,
		RetrievedAt: c.retrievedAt(),
		Series:      series,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Series) },
		func(n int) { out.Series = out.Series[:n] },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; narrow by elements, data_times, or smaller limit."
		},
	)
	return out, nil
}

// --- 9. Health Weather ---

type HealthWeatherParams struct {
	IndexType string // cold_5d, cold_72h, temp_diff_5d, temp_diff_72h, heat_5d
	Counties  []string
	Towns     []string
	TimeFrom  string
	TimeTo    string
}

func (c *Client) GetHealthWeather(ctx context.Context, params HealthWeatherParams) (HealthWeatherOutput, error) {
	idxType := strings.ToLower(strings.TrimSpace(params.IndexType))
	counties, err := ResolveCounties(params.Counties)
	if err != nil {
		return HealthWeatherOutput{}, err
	}
	towns := NormalizePlaceNames(params.Towns)

	var (
		dataID string
		fetch  func(context.Context) (*cwa.HealthForecastResponse, error)
		key    string
	)
	switch idxType {
	case "cold_5d":
		dataID = cwa.HealthColdInjury5DayID
		opts := &cwa.HealthDailyOptions{
			CountyName: counties,
			TownName:   towns,
			TimeFrom:   strings.TrimSpace(params.TimeFrom),
			TimeTo:     strings.TrimSpace(params.TimeTo),
			Sort:       []string{"StartTime"},
		}
		key = cacheKey(dataID, opts)
		fetch = func(ctx context.Context) (*cwa.HealthForecastResponse, error) {
			res, _, err := c.cwa.Health.GetColdInjury5Day(ctx, opts)
			if err != nil {
				return nil, c.wrapFetchError("fetch health weather", dataID, err)
			}
			return res, checkSuccess(dataID, res.Success)
		}
	case "temp_diff_5d":
		dataID = cwa.HealthTempDiff5DayID
		opts := &cwa.HealthDailyOptions{
			CountyName: counties,
			TownName:   towns,
			TimeFrom:   strings.TrimSpace(params.TimeFrom),
			TimeTo:     strings.TrimSpace(params.TimeTo),
			Sort:       []string{"StartTime"},
		}
		key = cacheKey(dataID, opts)
		fetch = func(ctx context.Context) (*cwa.HealthForecastResponse, error) {
			res, _, err := c.cwa.Health.GetTempDiff5Day(ctx, opts)
			if err != nil {
				return nil, c.wrapFetchError("fetch health weather", dataID, err)
			}
			return res, checkSuccess(dataID, res.Success)
		}
	case "cold_72h":
		dataID = cwa.HealthColdInjury72HourID
		opts := &cwa.HealthHourlyOptions{
			CountyName: counties,
			TownName:   towns,
			TimeFrom:   strings.TrimSpace(params.TimeFrom),
			TimeTo:     strings.TrimSpace(params.TimeTo),
			Sort:       []string{"IssueTime"},
		}
		key = cacheKey(dataID, opts)
		fetch = func(ctx context.Context) (*cwa.HealthForecastResponse, error) {
			res, _, err := c.cwa.Health.GetColdInjury72Hour(ctx, opts)
			if err != nil {
				return nil, c.wrapFetchError("fetch health weather", dataID, err)
			}
			return res, checkSuccess(dataID, res.Success)
		}
	case "temp_diff_72h":
		dataID = cwa.HealthTempDiff72HourID
		opts := &cwa.HealthHourlyOptions{
			CountyName: counties,
			TownName:   towns,
			TimeFrom:   strings.TrimSpace(params.TimeFrom),
			TimeTo:     strings.TrimSpace(params.TimeTo),
			Sort:       []string{"IssueTime"},
		}
		key = cacheKey(dataID, opts)
		fetch = func(ctx context.Context) (*cwa.HealthForecastResponse, error) {
			res, _, err := c.cwa.Health.GetTempDiff72Hour(ctx, opts)
			if err != nil {
				return nil, c.wrapFetchError("fetch health weather", dataID, err)
			}
			return res, checkSuccess(dataID, res.Success)
		}
	case "heat_5d":
		dataID = cwa.HealthHeatInjury5DayID
		opts := &cwa.HealthHourlyOptions{
			CountyName: counties,
			TownName:   towns,
			TimeFrom:   strings.TrimSpace(params.TimeFrom),
			TimeTo:     strings.TrimSpace(params.TimeTo),
			Sort:       []string{"IssueTime"},
		}
		key = cacheKey(dataID, opts)
		fetch = func(ctx context.Context) (*cwa.HealthForecastResponse, error) {
			res, _, err := c.cwa.Health.GetHeatInjury5Day(ctx, opts)
			if err != nil {
				return nil, c.wrapFetchError("fetch health weather", dataID, err)
			}
			return res, checkSuccess(dataID, res.Success)
		}
	default:
		return HealthWeatherOutput{}, fmt.Errorf("invalid index_type %q: must be one of cold_5d, cold_72h, temp_diff_5d, temp_diff_72h, heat_5d", params.IndexType)
	}

	resp, err := cachedFetch(ctx, c, key, ttlForecast, fetch)
	if err != nil {
		return HealthWeatherOutput{}, err
	}

	outCounties := make([]HealthCountySummary, 0, len(resp.Records.Locations))
	totalTowns := 0
	for _, countyLoc := range resp.Records.Locations {
		townList := make([]HealthTownSummary, 0, len(countyLoc.Location))
		for _, tLoc := range countyLoc.Location {
			periods := make([]HealthPeriodSummary, 0, len(tLoc.Time))
			for _, tm := range tLoc.Time {
				p := HealthPeriodSummary{
					StartTime: tm.StartTime,
					EndTime:   tm.EndTime,
					IssueTime: tm.IssueTime,
					MaxTempC:  tm.WeatherElements.MaxTemperature,
					MinTempC:  tm.WeatherElements.MinTemperature,
				}
				switch idxType {
				case "cold_5d", "cold_72h":
					p.Index = tm.WeatherElements.ColdInjuryIndex
					if tm.WeatherElements.ColdInjuryWarning != nil {
						p.Warning = *tm.WeatherElements.ColdInjuryWarning
					}
				case "temp_diff_5d", "temp_diff_72h":
					p.Index = tm.WeatherElements.TemperatureDifferenceIndex
					if tm.WeatherElements.TemperatureDifferenceWarning != nil {
						p.Warning = *tm.WeatherElements.TemperatureDifferenceWarning
					}
				case "heat_5d":
					p.Index = tm.WeatherElements.HeatInjuryIndex
					if tm.WeatherElements.HeatInjuryWarning != nil {
						p.Warning = *tm.WeatherElements.HeatInjuryWarning
					}
				}
				periods = append(periods, p)
			}
			townList = append(townList, HealthTownSummary{
				Township: tLoc.TownName,
				Periods:  periods,
			})
		}
		totalTowns += len(townList)
		outCounties = append(outCounties, HealthCountySummary{
			County:    countyLoc.CountyName,
			Townships: townList,
		})
	}

	out := HealthWeatherOutput{
		DatasetID:   dataID,
		IndexType:   idxType,
		Description: resp.Records.DatasetDescription,
		RetrievedAt: c.retrievedAt(),
		Count:       totalTowns,
		Counties:    outCounties,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Counties) },
		func(n int) {
			out.Counties = out.Counties[:n]
			total := 0
			for _, ct := range out.Counties {
				total += len(ct.Townships)
			}
			out.Count = total
		},
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; filter by counties, towns, or time_from/time_to."
		},
	)
	return out, nil
}

// --- 10. Astronomy ---

type AstronomyTimesParams struct {
	Body     string // "sun" (default) or "moon"
	Counties []string
	Dates    []string
	TimeFrom string
	TimeTo   string
}

func (c *Client) GetAstronomyTimes(ctx context.Context, params AstronomyTimesParams) (AstronomyTimesOutput, error) {
	body := strings.ToLower(strings.TrimSpace(params.Body))
	if body == "" {
		body = "sun"
	}
	counties, err := ResolveCounties(params.Counties)
	if err != nil {
		return AstronomyTimesOutput{}, err
	}
	dates := trimSlice(params.Dates)

	var out AstronomyTimesOutput
	switch body {
	case "sun":
		opts := &cwa.SunriseSunsetOptions{
			CountyName: counties,
			Date:       dates,
			TimeFrom:   strings.TrimSpace(params.TimeFrom),
			TimeTo:     strings.TrimSpace(params.TimeTo),
			Sort:       []string{"Date"},
		}
		resp, err := cachedFetch(ctx, c, cacheKey(cwa.SunriseSunsetID, opts), ttlAstronomy, func(ctx context.Context) (*cwa.SunriseSunsetResponse, error) {
			res, _, err := c.cwa.Astronomy.GetSunriseSunset(ctx, opts)
			if err != nil {
				return nil, c.wrapFetchError("fetch sunrise/sunset", cwa.SunriseSunsetID, err)
			}
			return res, checkSuccess(cwa.SunriseSunsetID, res.Success)
		})
		if err != nil {
			return AstronomyTimesOutput{}, err
		}
		locs := make([]AstronomyCountySummary, 0, len(resp.Records.Locations.Location))
		for _, loc := range resp.Records.Locations.Location {
			days := make([]AstronomyDaySummary, 0, len(loc.Time))
			for _, t := range loc.Time {
				days = append(days, AstronomyDaySummary{
					Date:               t.Date,
					RiseTime:           t.SunRiseTime,
					RiseAzimuth:        t.SunRiseAZ,
					TransitTime:        t.SunTransitTime,
					TransitAltitude:    t.SunTransitAlt,
					SetTime:            t.SunSetTime,
					SetAzimuth:         t.SunSetAZ,
					BeginCivilTwilight: t.BeginCivilTwilightTime,
					EndCivilTwilight:   t.EndCivilTwilightTime,
				})
			}
			sort.SliceStable(days, func(i, j int) bool { return days[i].Date < days[j].Date })
			locs = append(locs, AstronomyCountySummary{County: loc.CountyName, Days: days})
		}
		out = AstronomyTimesOutput{
			DatasetID:   cwa.SunriseSunsetID,
			Body:        "sun",
			RetrievedAt: c.retrievedAt(),
			Count:       len(locs),
			Locations:   locs,
		}

	case "moon":
		opts := &cwa.MoonriseMoonsetOptions{
			CountyName: counties,
			Date:       dates,
			TimeFrom:   strings.TrimSpace(params.TimeFrom),
			TimeTo:     strings.TrimSpace(params.TimeTo),
			Sort:       []string{"Date"},
		}
		resp, err := cachedFetch(ctx, c, cacheKey(cwa.MoonriseMoonsetID, opts), ttlAstronomy, func(ctx context.Context) (*cwa.MoonriseMoonsetResponse, error) {
			res, _, err := c.cwa.Astronomy.GetMoonriseMoonset(ctx, opts)
			if err != nil {
				return nil, c.wrapFetchError("fetch moonrise/moonset", cwa.MoonriseMoonsetID, err)
			}
			return res, checkSuccess(cwa.MoonriseMoonsetID, res.Success)
		})
		if err != nil {
			return AstronomyTimesOutput{}, err
		}
		locs := make([]AstronomyCountySummary, 0, len(resp.Records.Locations.Location))
		for _, loc := range resp.Records.Locations.Location {
			days := make([]AstronomyDaySummary, 0, len(loc.Time))
			for _, t := range loc.Time {
				days = append(days, AstronomyDaySummary{
					Date:            t.Date,
					RiseTime:        t.MoonRiseTime,
					RiseAzimuth:     t.MoonRiseAZ,
					TransitTime:     t.MoonTransitTime,
					TransitAltitude: t.MoonTransitAlt,
					SetTime:         t.MoonSetTime,
					SetAzimuth:      t.MoonSetAZ,
				})
			}
			sort.SliceStable(days, func(i, j int) bool { return days[i].Date < days[j].Date })
			locs = append(locs, AstronomyCountySummary{County: loc.CountyName, Days: days})
		}
		out = AstronomyTimesOutput{
			DatasetID:   cwa.MoonriseMoonsetID,
			Body:        "moon",
			RetrievedAt: c.retrievedAt(),
			Count:       len(locs),
			Locations:   locs,
		}

	default:
		return AstronomyTimesOutput{}, fmt.Errorf("invalid body %q: must be \"sun\" or \"moon\"", params.Body)
	}

	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Locations) },
		func(n int) { out.Locations = out.Locations[:n]; out.Count = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; filter by counties, dates, or time_from/time_to."
		},
	)
	return out, nil
}

// --- 11. Climate ---

type ClimateObsParams struct {
	Dataset      string // "30d_obs" or "daily_rainfall"
	StationIDs   []string
	StationNames []string
	DataType     string // stationObsTimes, stationObsStatistics
	TimeFrom     string
	TimeTo       string
	Limit        int
}

func (c *Client) GetClimateObs(ctx context.Context, params ClimateObsParams) (ClimateObsOutput, error) {
	ds := strings.ToLower(strings.TrimSpace(params.Dataset))
	if ds == "" {
		ds = "30d_obs"
	}
	stationIDs := trimSlice(params.StationIDs)
	stationNames := NormalizePlaceNames(params.StationNames)
	limit := clampLimit(params.Limit, 20, maxListLimit)

	var out ClimateObsOutput
	switch ds {
	case "30d_obs":
		opts := &cwa.Climate30DayObsOptions{
			StationID:   stationIDs,
			StationName: stationNames,
			DataType:    strings.TrimSpace(params.DataType),
			TimeFrom:    strings.TrimSpace(params.TimeFrom),
			TimeTo:      strings.TrimSpace(params.TimeTo),
			Sort:        []string{"DateTime"},
		}
		resp, err := cachedFetch(ctx, c, cacheKey(cwa.Climate30DayObsID, opts), ttlObs, func(ctx context.Context) (*cwa.Climate30DayObsResponse, error) {
			res, _, err := c.cwa.Climate.Get30DayObs(ctx, opts)
			if err != nil {
				return nil, c.wrapFetchError("fetch 30d climate obs", cwa.Climate30DayObsID, err)
			}
			return res, checkSuccess(cwa.Climate30DayObsID, res.Success)
		})
		if err != nil {
			return ClimateObsOutput{}, err
		}
		stations := make([]ClimateStationObs, 0, len(resp.Records.Location))
		for _, loc := range resp.Records.Location {
			entry := ClimateStationObs{
				StationID:     loc.Station.StationID,
				StationName:   loc.Station.StationName,
				StationNameEN: loc.Station.StationNameEN,
			}
			if loc.StationObsTimes != nil {
				obs := loc.StationObsTimes.StationObsTime
				if len(obs) > limit {
					obs = obs[len(obs)-limit:]
				}
				entry.HourlyObs = obs
			}
			if loc.StationObsStatistics != nil && loc.StationObsStatistics.AirTemperature != nil {
				entry.DailyTempStats = loc.StationObsStatistics.AirTemperature.Daily
			}
			stations = append(stations, entry)
		}
		out = ClimateObsOutput{
			DatasetID:   cwa.Climate30DayObsID,
			Dataset:     ds,
			RetrievedAt: c.retrievedAt(),
			Count:       len(stations),
			Stations:    stations,
		}

	case "daily_rainfall":
		opts := &cwa.ClimateDailyRainfallOptions{
			StationID:   stationIDs,
			StationName: stationNames,
			DataType:    strings.TrimSpace(params.DataType),
			TimeFrom:    strings.TrimSpace(params.TimeFrom),
			TimeTo:      strings.TrimSpace(params.TimeTo),
			Sort:        []string{"Date"},
		}
		resp, err := cachedFetch(ctx, c, cacheKey(cwa.ClimateDailyRainfallID, opts), ttlObs, func(ctx context.Context) (*cwa.ClimateDailyRainfallResponse, error) {
			res, _, err := c.cwa.Climate.GetDailyRainfall(ctx, opts)
			if err != nil {
				return nil, c.wrapFetchError("fetch climate daily rainfall", cwa.ClimateDailyRainfallID, err)
			}
			return res, checkSuccess(cwa.ClimateDailyRainfallID, res.Success)
		})
		if err != nil {
			return ClimateObsOutput{}, err
		}
		stations := make([]ClimateStationObs, 0, len(resp.Records.Location))
		for _, loc := range resp.Records.Location {
			entry := ClimateStationObs{
				StationID:     loc.Station.StationID,
				StationName:   loc.Station.StationName,
				StationNameEN: loc.Station.StationNameEN,
			}
			if loc.StationObsTimes != nil {
				obs := loc.StationObsTimes.StationObsTime
				if len(obs) > limit {
					obs = obs[len(obs)-limit:]
				}
				entry.DailyRainfall = obs
			}
			if loc.StationObsStatistics != nil && loc.StationObsStatistics.Precipitation != nil {
				entry.MonthlyRainStats = loc.StationObsStatistics.Precipitation.Monthly
			}
			stations = append(stations, entry)
		}
		out = ClimateObsOutput{
			DatasetID:   cwa.ClimateDailyRainfallID,
			Dataset:     ds,
			RetrievedAt: c.retrievedAt(),
			Count:       len(stations),
			Stations:    stations,
		}

	default:
		return ClimateObsOutput{}, fmt.Errorf("invalid dataset %q: must be \"30d_obs\" or \"daily_rainfall\"", params.Dataset)
	}

	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Stations) },
		func(n int) { out.Stations = out.Stations[:n]; out.Count = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; specify station_ids, station_names, time_from/time_to, or a smaller limit."
		},
	)
	return out, nil
}

type ClimateMonthlyAvgParams struct {
	StationIDs []string
	Months     []string
	Elements   []string
	Limit      int
}

func (c *Client) GetClimateMonthlyAverage(ctx context.Context, params ClimateMonthlyAvgParams) (ClimateMonthlyAvgOutput, error) {
	limit := clampLimit(params.Limit, 10, maxListLimit)
	opts := &cwa.ClimateMonthlyAvgOptions{
		StationID:      trimSlice(params.StationIDs),
		Month:          trimSlice(params.Months),
		WeatherElement: trimSlice(params.Elements),
		Limit:          limit,
	}

	resp, err := cachedFetch(ctx, c, cacheKey(cwa.ClimateMonthlyAvgID, opts), ttlClimate, func(ctx context.Context) (*cwa.ClimateMonthlyAvgResponse, error) {
		res, _, err := c.cwa.Climate.GetMonthlyAverage(ctx, opts)
		if err != nil {
			return nil, c.wrapFetchError("fetch climate monthly average", cwa.ClimateMonthlyAvgID, err)
		}
		return res, checkSuccess(cwa.ClimateMonthlyAvgID, res.Success)
	})
	if err != nil {
		return ClimateMonthlyAvgOutput{}, err
	}

	locs := resp.Records.Data.SurfaceObs.Location
	truncated := false
	truncatedHint := ""
	if len(locs) > limit {
		locs = locs[:limit]
		truncated = true
		truncatedHint = "Results limited by limit parameter; specify station_ids, months, or elements."
	}

	out := ClimateMonthlyAvgOutput{
		DatasetID:     cwa.ClimateMonthlyAvgID,
		RetrievedAt:   c.retrievedAt(),
		Truncated:     truncated,
		TruncatedHint: truncatedHint,
		Count:         len(locs),
		Stations:      locs,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Stations) },
		func(n int) { out.Stations = out.Stations[:n]; out.Count = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; specify station_ids, months, elements, or a smaller limit."
		},
	)
	return out, nil
}

// --- 12. Raw Datastore Query ---

type DatastoreQueryParams struct {
	DataID   string
	Params   map[string]string
	MaxBytes int
}

func (c *Client) QueryDatastore(ctx context.Context, params DatastoreQueryParams) (DatastoreQueryOutput, error) {
	if err := c.requireAPIKey(); err != nil {
		return DatastoreQueryOutput{}, err
	}

	dataID := strings.ToUpper(strings.TrimSpace(params.DataID))
	if !IsKnownDatasetID(dataID) {
		return DatastoreQueryOutput{}, fmt.Errorf("unknown or unsupported data_id %q: must be one of the 82 CWA datasets listed in cwa://datasets/catalog", params.DataID)
	}

	maxBytes := params.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultDatastoreMaxBytes
	}
	if maxBytes > maxDatastoreMaxBytes {
		maxBytes = maxDatastoreMaxBytes
	}

	values := url.Values{}
	for k, v := range params.Params {
		trimmedKey := strings.TrimSpace(k)
		if trimmedKey == "" || strings.EqualFold(trimmedKey, "Authorization") {
			continue
		}
		values.Set(trimmedKey, v)
	}

	fetchCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	if err := c.acquireSlot(fetchCtx); err != nil {
		return DatastoreQueryOutput{}, translateContextError(err)
	}
	defer c.releaseSlot()

	lb := limitedBuffer{max: maxBytes}
	if _, err := c.cwa.Datastore(fetchCtx, dataID, values, &lb); err != nil {
		if errors.Is(err, errDatastoreResponseTooLarge) {
			return DatastoreQueryOutput{}, fmt.Errorf("CWA datastore %s response exceeded max_bytes (%d bytes); narrow the query using params (e.g. limit, locationName, timeFrom/timeTo) or increase max_bytes up to %d", dataID, maxBytes, maxDatastoreMaxBytes)
		}
		return DatastoreQueryOutput{}, c.wrapFetchError("query datastore", dataID, err)
	}

	raw := lb.buf.Bytes()
	totalSize := len(raw)

	// Verify CWA success field if present in JSON object.
	var envelope struct {
		Success      string `json:"success"`
		SuccessUpper string `json:"Success"`
	}
	if json.Unmarshal(raw, &envelope) == nil {
		if envelope.Success != "" && !strings.EqualFold(envelope.Success, "true") {
			return DatastoreQueryOutput{}, fmt.Errorf("CWA datastore %s returned success=%q", dataID, envelope.Success)
		}
		if envelope.SuccessUpper != "" && !strings.EqualFold(envelope.SuccessUpper, "true") {
			return DatastoreQueryOutput{}, fmt.Errorf("CWA datastore %s returned Success=%q", dataID, envelope.SuccessUpper)
		}
	}

	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return DatastoreQueryOutput{}, fmt.Errorf("CWA datastore %s returned invalid JSON: %w", dataID, err)
	}

	return DatastoreQueryOutput{
		DatasetID:   dataID,
		RetrievedAt: c.retrievedAt(),
		TotalSize:   totalSize,
		Data:        parsed,
	}, nil
}
