package cwaadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	cwa "github.com/minchao/go-cwa"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

const (
	ttlStations  = 24 * time.Hour
	ttlAstronomy = 12 * time.Hour
	ttlClimate   = 12 * time.Hour
	ttlForecast  = 10 * time.Minute
	ttlObs       = 3 * time.Minute
	ttlAlert     = 60 * time.Second

	defaultListLimit      = 20
	maxListLimit          = 100
	defaultTimeout        = 15 * time.Second
	defaultMaxConcurrency = 8
)

// ErrMissingAPIKey is returned when a tool requiring the CWA API is called without CWA_API_KEY configured.
var ErrMissingAPIKey = errors.New("CWA_API_KEY is not configured; register for an authorization key at https://opendata.cwa.gov.tw/ and set the CWA_API_KEY environment variable")

// Options configures the CWA Adapter client.
type Options struct {
	APIKey         string
	BaseURL        string
	HTTPClient     *http.Client
	Timeout        time.Duration
	CacheEnabled   bool
	CacheMaxBytes  int64
	MaxConcurrency int
	MaxOutputBytes int
	Logger         *slog.Logger
}

// Client wraps minchao/go-cwa with normalization, byte-bounded TTL caching, singleflight,
// outbound concurrency limiting, CWA success validation, and LLM-friendly compact DTO conversion.
type Client struct {
	apiKey         string
	cwa            *cwa.Client
	timeout        time.Duration
	cacheEnabled   bool
	cache          *ttlLRUCache
	sem            chan struct{}
	maxOutputBytes int
	logger         *slog.Logger
	now            func() time.Time
	sf             singleflight.Group
}

// NewClient constructs a new CWA Adapter client.
// When opts.APIKey is empty, the client still initializes so MCP server discovery can proceed,
// and returns ErrMissingAPIKey when an upstream CWA API call is attempted.
func NewClient(opts Options) (*Client, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: timeout}
	}

	cwaClient := cwa.NewClient(opts.APIKey, httpClient)
	if opts.BaseURL != "" {
		u, err := url.Parse(opts.BaseURL)
		if err != nil {
			return nil, fmt.Errorf("invalid CWA base URL %q: %w", opts.BaseURL, err)
		}
		if !strings.HasSuffix(u.Path, "/") {
			u.Path += "/"
		}
		cwaClient.BaseURL = u
	}

	var cache *ttlLRUCache
	if opts.CacheEnabled {
		cache = newTTLLRUCache(opts.CacheMaxBytes)
	}

	maxConcurrency := opts.MaxConcurrency
	if maxConcurrency <= 0 {
		maxConcurrency = defaultMaxConcurrency
	}

	maxOutputBytes := opts.MaxOutputBytes
	if maxOutputBytes <= 0 {
		maxOutputBytes = defaultMaxOutputBytes
	}

	return &Client{
		apiKey:         strings.TrimSpace(opts.APIKey),
		cwa:            cwaClient,
		timeout:        timeout,
		cacheEnabled:   opts.CacheEnabled,
		cache:          cache,
		sem:            make(chan struct{}, maxConcurrency),
		maxOutputBytes: maxOutputBytes,
		logger:         opts.Logger,
		now:            time.Now,
	}, nil
}

// HasAPIKey reports whether a CWA authorization key is configured.
func (c *Client) HasAPIKey() bool {
	return c.apiKey != ""
}

// ToolTimeout returns the overall time budget for a single MCP tool call (1.5x the
// per-request upstream timeout).
func (c *Client) ToolTimeout() time.Duration {
	return c.timeout + c.timeout/2
}

func (c *Client) requireAPIKey() error {
	if c.apiKey == "" {
		return ErrMissingAPIKey
	}
	return nil
}

func (c *Client) retrievedAt() string {
	return formatTaipeiTime(c.now())
}

func checkSuccess(datasetID, success string) error {
	if !strings.EqualFold(strings.TrimSpace(success), "true") {
		return fmt.Errorf("CWA API dataset %s returned success=%q", datasetID, success)
	}
	return nil
}

func (c *Client) acquireSlot(ctx context.Context) error {
	if c.sem == nil {
		return nil
	}
	select {
	case c.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) releaseSlot() {
	if c.sem != nil {
		<-c.sem
	}
}

func cachedFetch[T any](ctx context.Context, c *Client, key string, ttl time.Duration, fetch func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := c.requireAPIKey(); err != nil {
		return zero, err
	}

	if err := ctx.Err(); err != nil {
		return zero, translateContextError(err)
	}

	if c.cacheEnabled && c.cache != nil {
		if val, ok := c.cache.Get(key); ok {
			return val.(T), nil
		}
	}

	// Detach cancellation so one cancelled caller does not abort a shared in-flight fetch
	// awaited by other concurrent callers; enforce explicit upstream timeout instead.
	ch := c.sf.DoChan(key, func() (any, error) {
		if c.cacheEnabled && c.cache != nil {
			if val, ok := c.cache.Get(key); ok {
				return val, nil
			}
		}

		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.timeout)
		defer cancel()

		if err := c.acquireSlot(fetchCtx); err != nil {
			return zero, translateContextError(err)
		}
		defer c.releaseSlot()

		res, err := fetch(fetchCtx)
		if err != nil {
			return zero, err
		}
		if c.cacheEnabled && c.cache != nil {
			c.cache.Set(key, res, ttl)
		}
		return res, nil
	})

	select {
	case <-ctx.Done():
		return zero, translateContextError(ctx.Err())
	case r := <-ch:
		if r.Err != nil {
			return zero, r.Err
		}
		return r.Val.(T), nil
	}
}

func translateContextError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("CWA API request timed out; try narrowing your query or retrying (%w)", context.DeadlineExceeded)
	}
	return err
}

func cacheKey(prefix string, parts ...any) string {
	b, _ := json.Marshal(parts)
	return prefix + ":" + string(b)
}

func clampLimit(limit, def, max int) int {
	if limit <= 0 {
		return def
	}
	if limit > max {
		return max
	}
	return limit
}

// --- 1. Forecasts ---

type Forecast36hParams struct {
	Counties []string
	Elements []string
	TimeFrom string
	TimeTo   string
}

func (c *Client) Get36HourForecast(ctx context.Context, params Forecast36hParams) (Forecast36hOutput, error) {
	counties, err := ResolveCounties(params.Counties)
	if err != nil {
		return Forecast36hOutput{}, err
	}
	elements := trimSlice(params.Elements)
	opts := &cwa.Forecast36HourOptions{
		LocationName: counties,
		ElementName:  elements,
		TimeFrom:     strings.TrimSpace(params.TimeFrom),
		TimeTo:       strings.TrimSpace(params.TimeTo),
	}

	key := cacheKey(cwa.F36HW, opts)
	resp, err := cachedFetch(ctx, c, key, ttlForecast, func(ctx context.Context) (*cwa.Forecast36HourWeather, error) {
		res, _, err := c.cwa.Forecasts.Get36HourWeather(ctx, opts)
		if err != nil {
			return nil, c.wrapFetchError("fetch 36h forecast", cwa.F36HW, err)
		}
		if err := checkSuccess(cwa.F36HW, res.Success); err != nil {
			return nil, err
		}
		return res, nil
	})
	if err != nil {
		return Forecast36hOutput{}, err
	}

	locations := make([]CountyForecast36h, 0, len(resp.Records.Location))
	for _, loc := range resp.Records.Location {
		elems := make([]Forecast36hElement, 0, len(loc.WeatherElement))
		for _, we := range loc.WeatherElement {
			periods := make([]Forecast36hPeriod, 0, len(we.Time))
			for _, t := range we.Time {
				unit := ""
				if t.Parameter.ParameterUnit != nil {
					unit = *t.Parameter.ParameterUnit
				}
				periods = append(periods, Forecast36hPeriod{
					StartTime: t.StartTime,
					EndTime:   t.EndTime,
					Value:     t.Parameter.ParameterName,
					Unit:      unit,
				})
			}
			elems = append(elems, Forecast36hElement{
				Name:    we.ElementName,
				Periods: periods,
			})
		}
		locations = append(locations, CountyForecast36h{
			County:   loc.LocationName,
			Elements: elems,
		})
	}

	out := Forecast36hOutput{
		DatasetID:   cwa.F36HW,
		Description: resp.Records.DatasetDescription,
		RetrievedAt: c.retrievedAt(),
		Count:       len(locations),
		Locations:   locations,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Locations) },
		func(n int) { out.Locations = out.Locations[:n]; out.Count = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; specify counties, elements, or time_from/time_to to narrow results."
		},
	)
	return out, nil
}

type TownshipForecastParams struct {
	Counties []string
	Towns    []string
	Range    string // "3d" (default) or "7d"
	Elements []string
	TimeFrom string
	TimeTo   string
}

func (c *Client) GetTownshipForecast(ctx context.Context, params TownshipForecastParams) (TownshipForecastOutput, error) {
	counties, err := ResolveCounties(params.Counties)
	if err != nil {
		return TownshipForecastOutput{}, err
	}

	rng := strings.ToLower(strings.TrimSpace(params.Range))
	if rng == "" {
		rng = "3d"
	}
	var (
		dsType          cwa.DataSetType
		taiwanDataID    string
		defaultElements []string
	)
	switch rng {
	case "3d", "3day", "3days":
		rng = "3d"
		dsType = cwa.DataSetTypeFTW3Day
		taiwanDataID = cwa.FTW3DayTaiwan
		defaultElements = Default3DayTownshipElements
	case "7d", "7day", "7days", "1w", "week":
		rng = "7d"
		dsType = cwa.DataSetTypeFTW7Day
		taiwanDataID = cwa.FTW7DayTaiwan
		defaultElements = Default7DayTownshipElements
	default:
		return TownshipForecastOutput{}, fmt.Errorf("invalid range %q: must be \"3d\" or \"7d\"", params.Range)
	}

	elements := NormalizePlaceNames(params.Elements)
	if len(elements) == 0 {
		elements = defaultElements
	}
	towns, townCounties, err := ResolveTowns(params.Towns, counties)
	if err != nil {
		return TownshipForecastOutput{}, err
	}
	if len(counties) == 0 && len(townCounties) > 0 {
		// Towns given without counties: query the counties they belong to (板橋 -> 新北市).
		if len(townCounties) > 5 {
			return TownshipForecastOutput{}, fmt.Errorf("the requested towns span %d counties (%s); at most 5 counties can be queried at township level per request", len(townCounties), strings.Join(townCounties, ", "))
		}
		counties = townCounties
	}

	var (
		dataIDs  []string
		note     string
		baseOpts cwa.TownshipForecastOptions
		key      string
		useAllTW bool
	)

	if len(counties) == 0 || len(counties) > 5 {
		// Route nationwide or >5-county queries to county-level summary F-D0047-089 (3d) / F-D0047-091 (7d).
		useAllTW = true
		dataIDs = []string{taiwanDataID}
		baseOpts = cwa.TownshipForecastOptions{
			LocationName: counties,
			ElementName:  elements,
			TimeFrom:     strings.TrimSpace(params.TimeFrom),
			TimeTo:       strings.TrimSpace(params.TimeTo),
		}
		if len(towns) > 0 {
			note = fmt.Sprintf("Using county-level Taiwan summary (%s) because %d counties were requested; towns filter was ignored (specify 1 to 5 counties for township-level forecasts).", taiwanDataID, len(counties))
		}
		key = cacheKey("township:all", taiwanDataID, baseOpts)
	} else {
		dataIDs = make([]string, 0, len(counties))
		for _, county := range counties {
			loc, err := cwa.FindLocationByName(county)
			if err != nil {
				return TownshipForecastOutput{}, fmt.Errorf("unknown county %q: use Taiwan county/city names such as 臺北市, 新北市, 臺中市, 高雄市", county)
			}
			for _, ds := range loc.DataSet {
				if ds.Type == dsType {
					dataIDs = append(dataIDs, ds.Name)
					break
				}
			}
		}
		baseOpts = cwa.TownshipForecastOptions{
			LocationName: towns,
			ElementName:  elements,
			TimeFrom:     strings.TrimSpace(params.TimeFrom),
			TimeTo:       strings.TrimSpace(params.TimeTo),
		}
		key = cacheKey("township", dataIDs, baseOpts)
	}

	resp, err := cachedFetch(ctx, c, key, ttlForecast, func(ctx context.Context) (*cwa.ForecastTownshipsWeather, error) {
		var (
			res *cwa.ForecastTownshipsWeather
			err error
		)
		if useAllTW || len(dataIDs) == 1 {
			res, _, err = c.cwa.Forecasts.GetTownshipsWeatherByDataID(ctx, dataIDs[0], &baseOpts)
		} else {
			res, _, err = c.cwa.Forecasts.GetTownshipsWeatherByLocations(ctx, &cwa.TownshipsForecastOptions{
				LocationID:              dataIDs,
				TownshipForecastOptions: baseOpts,
			})
		}
		if err != nil {
			return nil, c.wrapFetchError("fetch township forecast", strings.Join(dataIDs, ","), err)
		}
		if err := checkSuccess(strings.Join(dataIDs, ","), res.Success); err != nil {
			return nil, err
		}
		return res, nil
	})
	if err != nil {
		return TownshipForecastOutput{}, err
	}

	countyForecasts := make([]TownshipCountyForecast, 0, len(resp.Records.Locations))
	totalTownships := 0
	for _, group := range resp.Records.Locations {
		countyName := ""
		if group.LocationsName != nil {
			countyName = *group.LocationsName
		}
		townList := make([]TownshipForecastSummary, 0, len(group.Location))
		for _, loc := range group.Location {
			elems := make([]TownshipForecastElement, 0, len(loc.WeatherElement))
			for _, we := range loc.WeatherElement {
				periods := make([]TownshipForecastPeriod, 0, len(we.Time))
				for _, t := range we.Time {
					p := TownshipForecastPeriod{
						Values: compactTownshipValues(t.ElementValue),
					}
					if t.DataTime != nil {
						p.DataTime = *t.DataTime
					}
					if t.StartTime != nil {
						p.StartTime = *t.StartTime
					}
					if t.EndTime != nil {
						p.EndTime = *t.EndTime
					}
					periods = append(periods, p)
				}
				elems = append(elems, TownshipForecastElement{
					Name:    we.ElementName,
					Periods: periods,
				})
			}
			townList = append(townList, TownshipForecastSummary{
				Township:  loc.LocationName,
				Latitude:  loc.Latitude,
				Longitude: loc.Longitude,
				Elements:  elems,
			})
		}
		totalTownships += len(townList)
		countyForecasts = append(countyForecasts, TownshipCountyForecast{
			County:      countyName,
			DatasetID:   group.Dataid,
			Description: group.DatasetDescription,
			Townships:   townList,
		})
	}

	out := TownshipForecastOutput{
		DatasetIDs:  dataIDs,
		Range:       rng,
		RetrievedAt: c.retrievedAt(),
		Note:        note,
		Count:       totalTownships,
		Counties:    countyForecasts,
	}
	recountTownships := func() int {
		n := 0
		for _, cf := range out.Counties {
			n += len(cf.Townships)
		}
		return n
	}
	// If single county has many townships, trim townships first so we don't drop the whole county.
	if len(out.Counties) == 1 && len(out.Counties[0].Townships) > 0 {
		fitOutputBudget(c.maxOutputBytes, &out,
			func() int { return len(out.Counties[0].Townships) },
			func(n int) {
				out.Counties[0].Townships = out.Counties[0].Townships[:n]
				out.Count = n
			},
			func() {
				out.Truncated = true
				out.TruncatedHint = "Output exceeded size limit; specify towns, elements, or time_from/time_to to narrow results."
			},
		)
	} else {
		fitOutputBudget(c.maxOutputBytes, &out,
			func() int { return len(out.Counties) },
			func(n int) {
				out.Counties = out.Counties[:n]
				out.Count = recountTownships()
			},
			func() {
				out.Truncated = true
				out.TruncatedHint = "Output exceeded size limit; specify fewer counties, towns, elements, or time_from/time_to to narrow results."
			},
		)
	}
	return out, nil
}

func compactTownshipValues(vals []cwa.FTWElementValue) map[string]string {
	m := make(map[string]string)
	for _, v := range vals {
		putIfClean(m, "temperature", v.Temperature)
		putIfClean(m, "max_temperature", v.MaxTemperature)
		putIfClean(m, "min_temperature", v.MinTemperature)
		putIfClean(m, "dew_point", v.DewPoint)
		putIfClean(m, "relative_humidity", v.RelativeHumidity)
		putIfClean(m, "apparent_temperature", v.ApparentTemperature)
		putIfClean(m, "max_apparent_temperature", v.MaxApparentTemperature)
		putIfClean(m, "min_apparent_temperature", v.MinApparentTemperature)
		putIfClean(m, "comfort_index", v.ComfortIndex)
		putIfClean(m, "comfort_index_description", v.ComfortIndexDescription)
		putIfClean(m, "max_comfort_index", v.MaxComfortIndex)
		putIfClean(m, "max_comfort_index_description", v.MaxComfortIndexDescription)
		putIfClean(m, "min_comfort_index", v.MinComfortIndex)
		putIfClean(m, "min_comfort_index_description", v.MinComfortIndexDescription)
		putIfClean(m, "wind_speed", v.WindSpeed)
		putIfClean(m, "beaufort_scale", v.BeaufortScale)
		putIfClean(m, "wind_direction", v.WindDirection)
		putIfClean(m, "probability_of_precipitation", v.ProbabilityOfPrecipitation)
		putIfClean(m, "weather", v.Weather)
		putIfClean(m, "weather_code", v.WeatherCode)
		putIfClean(m, "weather_description", v.WeatherDescription)
		putIfClean(m, "uv_index", v.UVIndex)
		putIfClean(m, "uv_exposure_level", v.UVExposureLevel)
	}
	return m
}

func putIfClean(m map[string]string, k, v string) {
	if clean := cleanTextField(v); clean != "" {
		m[k] = clean
	}
}

// --- 2. Station Observations ---

type StationWeatherParams struct {
	Source       string // "auto" (O-A0001-001) or "synoptic" (O-A0003-001)
	County       string
	Town         string
	StationNames []string
	StationIDs   []string
	Limit        int
}

func (c *Client) GetStationWeather(ctx context.Context, params StationWeatherParams) (StationWeatherOutput, error) {
	source := strings.ToLower(strings.TrimSpace(params.Source))
	if source == "" {
		source = "auto"
	}

	var dataID string
	switch source {
	case "auto":
		dataID = cwa.StationObsWeatherID
	case "synoptic":
		dataID = cwa.StationObsSynopticID
	default:
		return StationWeatherOutput{}, fmt.Errorf("invalid source %q: must be \"auto\" or \"synoptic\"", params.Source)
	}

	county, err := ResolveCounty(params.County)
	if err != nil {
		return StationWeatherOutput{}, err
	}

	// Cache compact station summaries (decoded & sentinel-cleaned) and filter in memory.
	allStations, err := cachedFetch(ctx, c, dataID+":full", ttlObs, func(ctx context.Context) ([]StationWeatherSummary, error) {
		var (
			res *cwa.StationWeatherResponse
			err error
		)
		if source == "synoptic" {
			res, _, err = c.cwa.StationObs.GetSynopticWeather(ctx, nil)
		} else {
			res, _, err = c.cwa.StationObs.GetWeather(ctx, nil)
		}
		if err != nil {
			return nil, c.wrapFetchError("fetch station weather", dataID, err)
		}
		if err := checkSuccess(dataID, res.Success); err != nil {
			return nil, err
		}
		summaries := make([]StationWeatherSummary, 0, len(res.Records.Station))
		for _, st := range res.Records.Station {
			summaries = append(summaries, toStationWeatherSummary(st))
		}
		return summaries, nil
	})
	if err != nil {
		return StationWeatherOutput{}, err
	}

	town := NormalizePlaceName(params.Town)
	stationNames := NormalizePlaceNames(params.StationNames)
	stationIDs := trimSlice(params.StationIDs)
	limit := clampLimit(params.Limit, defaultListLimit, maxListLimit)

	matched := make([]StationWeatherSummary, 0)
	for _, st := range allStations {
		if !matchStationSummaryFilter(st.StationID, st.StationName, st.County, st.Town, county, town, stationIDs, stationNames) {
			continue
		}
		matched = append(matched, st)
	}

	total := len(matched)
	truncated := false
	truncatedHint := ""
	if len(matched) > limit {
		matched = matched[:limit]
		truncated = true
		truncatedHint = "Results limited by limit parameter; narrow by county, town, station_names, or station_ids."
	}

	out := StationWeatherOutput{
		DatasetID:     dataID,
		Source:        source,
		RetrievedAt:   c.retrievedAt(),
		Truncated:     truncated,
		TruncatedHint: truncatedHint,
		Total:         total,
		Returned:      len(matched),
		Stations:      matched,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Stations) },
		func(n int) { out.Stations = out.Stations[:n]; out.Returned = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; narrow by county, town, station_names, station_ids, or smaller limit."
		},
	)
	return out, nil
}

func toStationWeatherSummary(st cwa.StationWeather) StationWeatherSummary {
	s := StationWeatherSummary{
		StationID:        st.StationID,
		StationName:      st.StationName,
		ObservedAt:       st.ObsTime.DateTime,
		Weather:          cleanTextField(st.WeatherElement.Weather),
		AirTemperatureC:  parseMetricFloat(st.WeatherElement.AirTemperature),
		RelativeHumidity: parseMetricFloat(st.WeatherElement.RelativeHumidity),
		WindDirectionDeg: parseMetricFloat(st.WeatherElement.WindDirection),
		WindSpeedMPS:     parseMetricFloat(st.WeatherElement.WindSpeed),
		AirPressureHPa:   parseMetricFloat(st.WeatherElement.AirPressure),
		UVIndex:          parseMetricFloat(st.WeatherElement.UVIndex),
		Visibility:       cleanTextField(st.WeatherElement.VisibilityDescription),
	}
	if st.GeoInfo != nil {
		s.County = st.GeoInfo.CountyName
		s.Town = st.GeoInfo.TownName
		s.AltitudeM = parseMetricFloat(st.GeoInfo.StationAltitude)
	}
	if st.WeatherElement.Now != nil {
		s.PrecipitationMM = parseMetricFloat(st.WeatherElement.Now.Precipitation)
	}
	if st.WeatherElement.GustInfo != nil {
		s.PeakGustSpeedMPS = parseMetricFloat(st.WeatherElement.GustInfo.PeakGustSpeed)
	}
	if st.WeatherElement.DailyExtreme != nil {
		if st.WeatherElement.DailyExtreme.DailyHigh != nil {
			s.DailyHighTempC = parseMetricFloat(st.WeatherElement.DailyExtreme.DailyHigh.TemperatureInfo.AirTemperature)
		}
		if st.WeatherElement.DailyExtreme.DailyLow != nil {
			s.DailyLowTempC = parseMetricFloat(st.WeatherElement.DailyExtreme.DailyLow.TemperatureInfo.AirTemperature)
		}
	}
	return s
}

type StationRainfallParams struct {
	County       string
	Town         string
	StationNames []string
	StationIDs   []string
	Limit        int
}

func (c *Client) GetStationRainfall(ctx context.Context, params StationRainfallParams) (StationRainfallOutput, error) {
	county, err := ResolveCounty(params.County)
	if err != nil {
		return StationRainfallOutput{}, err
	}

	allStations, err := cachedFetch(ctx, c, cwa.StationObsRainfallID+":full", ttlObs, func(ctx context.Context) ([]StationRainfallSummary, error) {
		res, _, err := c.cwa.StationObs.GetRainfall(ctx, nil)
		if err != nil {
			return nil, c.wrapFetchError("fetch station rainfall", cwa.StationObsRainfallID, err)
		}
		if err := checkSuccess(cwa.StationObsRainfallID, res.Success); err != nil {
			return nil, err
		}
		summaries := make([]StationRainfallSummary, 0, len(res.Records.Station))
		for _, st := range res.Records.Station {
			summaries = append(summaries, toStationRainfallSummary(st))
		}
		return summaries, nil
	})
	if err != nil {
		return StationRainfallOutput{}, err
	}

	town := NormalizePlaceName(params.Town)
	stationNames := NormalizePlaceNames(params.StationNames)
	stationIDs := trimSlice(params.StationIDs)
	limit := clampLimit(params.Limit, defaultListLimit, maxListLimit)

	matched := make([]StationRainfallSummary, 0)
	for _, st := range allStations {
		if !matchStationSummaryFilter(st.StationID, st.StationName, st.County, st.Town, county, town, stationIDs, stationNames) {
			continue
		}
		matched = append(matched, st)
	}

	total := len(matched)
	truncated := false
	truncatedHint := ""
	if len(matched) > limit {
		matched = matched[:limit]
		truncated = true
		truncatedHint = "Results limited by limit parameter; narrow by county, town, station_names, or station_ids."
	}

	out := StationRainfallOutput{
		DatasetID:     cwa.StationObsRainfallID,
		RetrievedAt:   c.retrievedAt(),
		Truncated:     truncated,
		TruncatedHint: truncatedHint,
		Total:         total,
		Returned:      len(matched),
		Stations:      matched,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Stations) },
		func(n int) { out.Stations = out.Stations[:n]; out.Returned = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; narrow by county, town, station_names, station_ids, or smaller limit."
		},
	)
	return out, nil
}

func toStationRainfallSummary(st cwa.StationRainfall) StationRainfallSummary {
	s := StationRainfallSummary{
		StationID:   st.StationID,
		StationName: st.StationName,
		Maintainer:  st.Maintainer,
		ObservedAt:  st.ObsTime.DateTime,
	}
	if st.GeoInfo != nil {
		s.County = st.GeoInfo.CountyName
		s.Town = st.GeoInfo.TownName
	}
	re := st.RainfallElement
	if re.Now != nil {
		s.NowMM = parseMetricFloat(re.Now.Precipitation)
	}
	if re.Past10Min != nil {
		s.Past10MinMM = parseMetricFloat(re.Past10Min.Precipitation)
	}
	if re.Past1hr != nil {
		s.Past1HrMM = parseMetricFloat(re.Past1hr.Precipitation)
	}
	if re.Past3hr != nil {
		s.Past3HrMM = parseMetricFloat(re.Past3hr.Precipitation)
	}
	if re.Past6Hr != nil {
		s.Past6HrMM = parseMetricFloat(re.Past6Hr.Precipitation)
	}
	if re.Past12hr != nil {
		s.Past12HrMM = parseMetricFloat(re.Past12hr.Precipitation)
	}
	if re.Past24hr != nil {
		s.Past24HrMM = parseMetricFloat(re.Past24hr.Precipitation)
	}
	if re.Past2days != nil {
		s.Past2DaysMM = parseMetricFloat(re.Past2days.Precipitation)
	}
	if re.Past3days != nil {
		s.Past3DaysMM = parseMetricFloat(re.Past3days.Precipitation)
	}
	return s
}

func matchStationSummaryFilter(id, name, stCounty, stTown, county, town string, ids, names []string) bool {
	if len(ids) > 0 && !slices.ContainsFunc(ids, func(target string) bool {
		return strings.EqualFold(target, id)
	}) {
		return false
	}
	if len(names) > 0 {
		normName := NormalizePlaceName(name)
		if !slices.ContainsFunc(names, func(target string) bool {
			return normName == target || strings.Contains(normName, target)
		}) {
			return false
		}
	}
	if county != "" {
		if NormalizeCounty(stCounty) != county {
			return false
		}
	}
	if town != "" {
		if !strings.Contains(NormalizePlaceName(stTown), town) {
			return false
		}
	}
	return true
}

// --- 3. Station Search ---

type SearchStationsParams struct {
	Type           string // "manned", "unmanned", or "all" (default)
	County         string
	Query          string
	IncludeRevoked bool
	Limit          int
}

func (c *Client) SearchStations(ctx context.Context, params SearchStationsParams) (SearchStationsOutput, error) {
	stType := strings.ToLower(strings.TrimSpace(params.Type))
	if stType == "" {
		stType = "all"
	}
	if stType != "manned" && stType != "unmanned" && stType != "all" {
		return SearchStationsOutput{}, fmt.Errorf("invalid type %q: must be \"manned\", \"unmanned\", or \"all\"", params.Type)
	}

	county, err := ResolveCounty(params.County)
	if err != nil {
		return SearchStationsOutput{}, err
	}

	var all []WeatherStationSummary
	switch stType {
	case "manned":
		list, err := c.fetchStationsMetadata(ctx, true, params.IncludeRevoked)
		if err != nil {
			return SearchStationsOutput{}, err
		}
		all = list
	case "unmanned":
		list, err := c.fetchStationsMetadata(ctx, false, params.IncludeRevoked)
		if err != nil {
			return SearchStationsOutput{}, err
		}
		all = list
	case "all":
		var mannedList, unmannedList []WeatherStationSummary
		g, gctx := errgroup.WithContext(ctx)
		g.Go(func() error {
			var err error
			mannedList, err = c.fetchStationsMetadata(gctx, true, params.IncludeRevoked)
			return err
		})
		g.Go(func() error {
			var err error
			unmannedList, err = c.fetchStationsMetadata(gctx, false, params.IncludeRevoked)
			return err
		})
		if err := g.Wait(); err != nil {
			return SearchStationsOutput{}, err
		}
		all = make([]WeatherStationSummary, 0, len(mannedList)+len(unmannedList))
		all = append(all, mannedList...)
		all = append(all, unmannedList...)
	}

	query := strings.ToLower(NormalizePlaceName(params.Query))
	limit := clampLimit(params.Limit, defaultListLimit, maxListLimit)

	matched := make([]WeatherStationSummary, 0)
	for _, st := range all {
		if county != "" && NormalizeCounty(st.County) != county {
			continue
		}
		if query != "" {
			if !strings.Contains(strings.ToLower(st.StationID), query) &&
				!strings.Contains(strings.ToLower(NormalizePlaceName(st.StationName)), query) &&
				!strings.Contains(strings.ToLower(st.StationNameEN), query) &&
				!strings.Contains(strings.ToLower(NormalizePlaceName(st.Address)), query) {
				continue
			}
		}
		matched = append(matched, st)
	}

	total := len(matched)
	truncated := false
	truncatedHint := ""
	if len(matched) > limit {
		matched = matched[:limit]
		truncated = true
		truncatedHint = "Results limited by limit parameter; narrow by county, query, or type."
	}

	out := SearchStationsOutput{
		RetrievedAt:   c.retrievedAt(),
		Truncated:     truncated,
		TruncatedHint: truncatedHint,
		Total:         total,
		Returned:      len(matched),
		Stations:      matched,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Stations) },
		func(n int) { out.Stations = out.Stations[:n]; out.Returned = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; narrow by county, query, type, or smaller limit."
		},
	)
	return out, nil
}

// GetActiveMannedStations returns all active manned stations (used by cwa://stations/manned resource and UV enrichment).
func (c *Client) GetActiveMannedStations(ctx context.Context) ([]WeatherStationSummary, error) {
	return c.fetchStationsMetadata(ctx, true, false)
}

// GetActiveUnmannedStations returns all active unmanned stations (used as UV enrichment fallback).
func (c *Client) GetActiveUnmannedStations(ctx context.Context) ([]WeatherStationSummary, error) {
	return c.fetchStationsMetadata(ctx, false, false)
}

func (c *Client) fetchStationsMetadata(ctx context.Context, manned, includeRevoked bool) ([]WeatherStationSummary, error) {
	dataID := cwa.ClimateMannedStationsID
	kind := "manned"
	if !manned {
		dataID = cwa.ClimateUnmannedStationsID
		kind = "unmanned"
	}

	var opts *cwa.ClimateStationsOptions
	suffix := "active"
	if !includeRevoked {
		opts = &cwa.ClimateStationsOptions{
			Status: []string{"現存測站"},
		}
	} else {
		suffix = "all"
	}

	return cachedFetch(ctx, c, dataID+":"+suffix, ttlStations, func(ctx context.Context) ([]WeatherStationSummary, error) {
		var (
			res *cwa.ClimateStationsResponse
			err error
		)
		if manned {
			res, _, err = c.cwa.Climate.GetMannedStations(ctx, opts)
		} else {
			res, _, err = c.cwa.Climate.GetUnmannedStations(ctx, opts)
		}
		if err != nil {
			return nil, c.wrapFetchError("fetch "+kind+" stations", dataID, err)
		}
		if err := checkSuccess(dataID, res.Success); err != nil {
			return nil, err
		}

		out := make([]WeatherStationSummary, 0, len(res.Records.Data.StationStatus.Station))
		for _, st := range res.Records.Data.StationStatus.Station {
			if !includeRevoked && st.Status != "" && st.Status != "現存測站" {
				continue
			}
			out = append(out, WeatherStationSummary{
				StationID:     st.StationID,
				StationName:   st.StationName,
				StationNameEN: st.StationNameEN,
				Type:          kind,
				County:        st.CountyName,
				Address:       st.Location,
				AltitudeM:     st.StationAltitude,
				Latitude:      st.StationLatitude,
				Longitude:     st.StationLongitude,
				Status:        st.Status,
			})
		}
		return out, nil
	})
}

// --- 4. Warnings & Advisories ---

type WeatherWarningsParams struct {
	Counties       []string
	Phenomena      []string
	IncludeDetails *bool
}

func (c *Client) GetWeatherWarnings(ctx context.Context, params WeatherWarningsParams) (WeatherWarningsOutput, error) {
	counties, err := ResolveCounties(params.Counties)
	if err != nil {
		return WeatherWarningsOutput{}, err
	}
	phenomena := trimSlice(params.Phenomena)
	includeDetails := true
	if params.IncludeDetails != nil {
		includeDetails = *params.IncludeDetails
	}

	countyOpts := &cwa.WarningOptions{
		LocationName: counties,
		Phenomena:    phenomena,
	}
	var (
		countyResp *cwa.CountyWarningsResponse
		detailResp *cwa.WarningContentsResponse
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		countyResp, err = cachedFetch(gctx, c, cacheKey(cwa.WarningCountyID, countyOpts), ttlAlert, func(ctx context.Context) (*cwa.CountyWarningsResponse, error) {
			res, _, err := c.cwa.Warnings.GetCountyWarnings(ctx, countyOpts)
			if err != nil {
				return nil, c.wrapFetchError("fetch county warnings", cwa.WarningCountyID, err)
			}
			if err := checkSuccess(cwa.WarningCountyID, res.Success); err != nil {
				return nil, err
			}
			return res, nil
		})
		return err
	})
	if includeDetails {
		// Fetch full W-C0033-002 in parallel and filter in memory so regional zone names
		// (e.g. 基隆北海岸, 恆春半島, 蘭嶼綠島) are matched accurately.
		g.Go(func() error {
			var err error
			detailResp, err = cachedFetch(gctx, c, cwa.WarningContentID+":full", ttlAlert, func(ctx context.Context) (*cwa.WarningContentsResponse, error) {
				res, _, err := c.cwa.Warnings.GetWarningContents(ctx, nil)
				if err != nil {
					return nil, c.wrapFetchError("fetch warning bulletins", cwa.WarningContentID, err)
				}
				if err := checkSuccess(cwa.WarningContentID, res.Success); err != nil {
					return nil, err
				}
				return res, nil
			})
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return WeatherWarningsOutput{}, err
	}

	countyWarnings := make([]CountyWarningSummary, 0)
	for _, loc := range countyResp.Records.Location {
		if len(loc.HazardConditions.Hazards) == 0 && len(counties) == 0 {
			continue
		}
		hazards := make([]HazardSummary, 0, len(loc.HazardConditions.Hazards))
		for _, h := range loc.HazardConditions.Hazards {
			hazards = append(hazards, HazardSummary{
				Phenomena:    h.Info.Phenomena,
				Significance: h.Info.Significance,
				StartTime:    h.ValidTime.StartTime,
				EndTime:      h.ValidTime.EndTime,
			})
		}
		countyWarnings = append(countyWarnings, CountyWarningSummary{
			County:  loc.LocationName,
			Hazards: hazards,
		})
	}

	datasetIDs := []string{cwa.WarningCountyID}
	var bulletins []WarningBulletinSummary
	if includeDetails {
		datasetIDs = append(datasetIDs, cwa.WarningContentID)

		for _, rec := range detailResp.Records.Record {
			var recPhenomena []string
			var recAreas []string
			for _, h := range rec.HazardConditions.Hazards.Hazard {
				if h.Info.Phenomena != "" && !slices.Contains(recPhenomena, h.Info.Phenomena) {
					recPhenomena = append(recPhenomena, h.Info.Phenomena)
				}
				for _, area := range h.Info.AffectedAreas.Location {
					if area.LocationName != "" && !slices.Contains(recAreas, area.LocationName) {
						recAreas = append(recAreas, area.LocationName)
					}
				}
			}

			if len(phenomena) > 0 && !slices.ContainsFunc(recPhenomena, func(p string) bool {
				return slices.Contains(phenomena, p)
			}) {
				continue
			}

			if len(counties) > 0 {
				matchedCounty := false
				for _, targetCounty := range counties {
					for _, area := range recAreas {
						if warningAreaMatchesCounty(area, targetCounty) {
							matchedCounty = true
							break
						}
					}
					if matchedCounty {
						break
					}
				}
				if !matchedCounty {
					continue
				}
			}

			bulletins = append(bulletins, WarningBulletinSummary{
				Description:   rec.DatasetInfo.DatasetDescription,
				IssueTime:     rec.DatasetInfo.IssueTime,
				ValidFrom:     rec.DatasetInfo.ValidTime.StartTime,
				ValidUntil:    rec.DatasetInfo.ValidTime.EndTime,
				Phenomena:     recPhenomena,
				AffectedAreas: recAreas,
				Content:       strings.TrimSpace(rec.Contents.Content.ContentText),
			})
		}
	}

	out := WeatherWarningsOutput{
		DatasetIDs:     datasetIDs,
		RetrievedAt:    c.retrievedAt(),
		CountyWarnings: countyWarnings,
		Bulletins:      bulletins,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Bulletins) },
		func(n int) { out.Bulletins = out.Bulletins[:n] },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; filter by counties, phenomena, or set include_details=false."
		},
	)
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.CountyWarnings) },
		func(n int) { out.CountyWarnings = out.CountyWarnings[:n] },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; filter by counties or phenomena."
		},
	)
	return out, nil
}

type WeatherAdvisoriesParams struct {
	Type           string // heavy_rain, low_temp, high_temp, strong_wind, dense_fog
	Counties       []string
	Towns          []string
	IncludeExpired bool
}

func (c *Client) GetWeatherAdvisories(ctx context.Context, params WeatherAdvisoriesParams) (WeatherAdvisoriesOutput, error) {
	advType := strings.ToLower(strings.TrimSpace(params.Type))
	var (
		dataID string
		fetch  func(context.Context, *cwa.CAPWarningOptions) (*cwa.CAPWarningResponse, *http.Response, error)
	)
	switch advType {
	case "heavy_rain":
		dataID = cwa.WarningHeavyRainID
		fetch = c.cwa.Warnings.GetHeavyRainWarnings
	case "low_temp":
		dataID = cwa.WarningLowTempID
		fetch = c.cwa.Warnings.GetLowTempWarnings
	case "high_temp":
		dataID = cwa.WarningHighTempID
		fetch = c.cwa.Warnings.GetHighTempWarnings
	case "strong_wind":
		dataID = cwa.WarningStrongWindID
		fetch = c.cwa.Warnings.GetStrongWindWarnings
	case "dense_fog":
		dataID = cwa.WarningDenseFogID
		fetch = c.cwa.Warnings.GetDenseFogWarnings
	default:
		return WeatherAdvisoriesOutput{}, fmt.Errorf("invalid advisory type %q: must be one of heavy_rain, low_temp, high_temp, strong_wind, dense_fog", params.Type)
	}

	counties, err := ResolveCounties(params.Counties)
	if err != nil {
		return WeatherAdvisoriesOutput{}, err
	}
	towns := NormalizePlaceNames(params.Towns)
	note := ""
	if advType == "dense_fog" && len(towns) > 0 {
		// W-C0033-010 does not support TownName filtering on CWA API.
		towns = nil
		note = "W-C0033-010 (dense_fog) does not support township-level filtering; towns filter was ignored."
	}

	opts := &cwa.CAPWarningOptions{
		CountyName: counties,
		TownName:   towns,
	}

	resp, err := cachedFetch(ctx, c, cacheKey(dataID, opts), ttlAlert, func(ctx context.Context) (*cwa.CAPWarningResponse, error) {
		res, _, err := fetch(ctx, opts)
		if err != nil {
			return nil, c.wrapFetchError("fetch "+advType+" advisories", dataID, err)
		}
		if err := checkSuccess(dataID, res.Success); err != nil {
			return nil, err
		}
		return res, nil
	})
	if err != nil {
		return WeatherAdvisoriesOutput{}, err
	}

	now := c.now()
	advisories := make([]CAPAdvisorySummary, 0, len(resp.Records.Info))
	for _, info := range resp.Records.Info {
		if !params.IncludeExpired && isExpiredCAPTime(info.Expires, now) {
			continue
		}
		areas := make([]string, 0, len(info.Area))
		for _, a := range info.Area {
			if a.AreaDesc != "" {
				areas = append(areas, a.AreaDesc)
			}
		}
		advisories = append(advisories, CAPAdvisorySummary{
			Event:         info.Event,
			Severity:      info.Severity,
			Urgency:       info.Urgency,
			Effective:     info.Effective,
			Expires:       info.Expires,
			Headline:      info.Headline,
			Description:   strings.TrimSpace(info.Description),
			Instruction:   strings.TrimSpace(info.Instruction),
			AffectedAreas: areas,
			Web:           info.Web,
		})
	}

	out := WeatherAdvisoriesOutput{
		DatasetID:   dataID,
		Type:        advType,
		RetrievedAt: c.retrievedAt(),
		Note:        note,
		Count:       len(advisories),
		Advisories:  advisories,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Advisories) },
		func(n int) { out.Advisories = out.Advisories[:n]; out.Count = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; filter by counties or towns."
		},
	)
	return out, nil
}

// --- 5. Typhoons ---

type TyphoonInfoParams struct {
	IncludeTracks  *bool
	TyphoonNames   []string
	Dataset        []string // AnalysisData, ForecastData
	IncludeExpired bool
}

func isASCIIString(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

func (c *Client) GetTyphoonInfo(ctx context.Context, params TyphoonInfoParams) (TyphoonInfoOutput, error) {
	includeTracks := true
	if params.IncludeTracks != nil {
		includeTracks = *params.IncludeTracks
	}
	names := trimSlice(params.TyphoonNames)
	datasets := trimSlice(params.Dataset)

	warnOpts := &cwa.TyphoonWarningOptions{}
	if len(names) > 0 {
		allASCII := true
		allNonASCII := true
		for _, n := range names {
			if isASCIIString(n) {
				allNonASCII = false
			} else {
				allASCII = false
			}
		}
		switch {
		case allASCII:
			warnOpts.TyphoonName = names
		case allNonASCII:
			warnOpts.CwaTyphoonName = names
		}
	}

	var (
		warnResp  *cwa.TyphoonWarningResponse
		trackResp *cwa.TropicalCycloneTrackResponse
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		var err error
		warnResp, err = cachedFetch(gctx, c, cacheKey(cwa.TyphoonWarningID, warnOpts), ttlAlert, func(ctx context.Context) (*cwa.TyphoonWarningResponse, error) {
			res, _, err := c.cwa.Typhoons.GetTyphoonWarnings(ctx, warnOpts)
			if err != nil {
				return nil, c.wrapFetchError("fetch typhoon warnings", cwa.TyphoonWarningID, err)
			}
			if err := checkSuccess(cwa.TyphoonWarningID, res.Success); err != nil {
				return nil, err
			}
			return res, nil
		})
		return err
	})
	if includeTracks {
		trackOpts := &cwa.TropicalCycloneTrackOptions{
			Dataset: datasets,
		}
		g.Go(func() error {
			var err error
			trackResp, err = cachedFetch(gctx, c, cacheKey(cwa.TropicalCycloneTrackID, trackOpts), ttlAlert, func(ctx context.Context) (*cwa.TropicalCycloneTrackResponse, error) {
				res, _, err := c.cwa.Typhoons.GetTropicalCycloneTracks(ctx, trackOpts)
				if err != nil {
					return nil, c.wrapFetchError("fetch tropical cyclone tracks", cwa.TropicalCycloneTrackID, err)
				}
				if err := checkSuccess(cwa.TropicalCycloneTrackID, res.Success); err != nil {
					return nil, err
				}
				return res, nil
			})
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return TyphoonInfoOutput{}, err
	}

	now := c.now()
	warnings := make([]TyphoonWarningSummary, 0, len(warnResp.Records.Info))
	for _, info := range warnResp.Records.Info {
		if !params.IncludeExpired && isExpiredCAPTime(info.Expires, now) {
			continue
		}
		if len(names) > 0 && !typhoonWarningMatchesNames(info, names) {
			continue
		}
		areas := make([]string, 0, len(info.Area))
		for _, a := range info.Area {
			if a.AreaDesc != "" {
				areas = append(areas, a.AreaDesc)
			}
		}
		var sections []cwa.TyphoonTextSection
		if info.Description != nil {
			sections = info.Description.Section
		}
		warnings = append(warnings, TyphoonWarningSummary{
			Headline:      info.Headline,
			Event:         info.Event,
			Severity:      info.Severity,
			Effective:     info.Effective,
			Expires:       info.Expires,
			AffectedAreas: areas,
			Sections:      sections,
			Instruction:   strings.TrimSpace(info.Instruction),
			Web:           info.Web,
		})
	}

	datasetIDs := []string{cwa.TyphoonWarningID}
	var tracks []TyphoonTrackSummary
	if includeTracks {
		datasetIDs = append(datasetIDs, cwa.TropicalCycloneTrackID)

		for _, tc := range trackResp.Records.TropicalCyclones.TropicalCyclone {
			if len(names) > 0 && !slices.ContainsFunc(names, func(target string) bool {
				return strings.EqualFold(tc.TyphoonName, target) ||
					strings.Contains(strings.ToLower(tc.TyphoonName), strings.ToLower(target)) ||
					strings.Contains(tc.CwaTyphoonName, target)
			}) {
				continue
			}
			entry := TyphoonTrackSummary{
				Year:           tc.Year,
				TyphoonName:    tc.TyphoonName,
				CwaTyphoonName: tc.CwaTyphoonName,
				CwaTdNo:        tc.CwaTdNo,
				CwaTyNo:        tc.CwaTyNo,
			}
			if tc.AnalysisData != nil {
				entry.AnalysisFixes = tc.AnalysisData.Fix
			}
			if tc.ForecastData != nil {
				entry.ForecastFixes = tc.ForecastData.Fix
			}
			tracks = append(tracks, entry)
		}
	}

	out := TyphoonInfoOutput{
		DatasetIDs:  datasetIDs,
		RetrievedAt: c.retrievedAt(),
		Warnings:    warnings,
		Tracks:      tracks,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Tracks) },
		func(n int) { out.Tracks = out.Tracks[:n] },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; filter by typhoon_names, dataset, or set include_tracks=false."
		},
	)
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Warnings) },
		func(n int) { out.Warnings = out.Warnings[:n] },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; filter by typhoon_names."
		},
	)
	return out, nil
}

func typhoonWarningMatchesNames(info cwa.TyphoonWarningInfo, names []string) bool {
	haystack := strings.ToLower(info.Headline)
	if info.Description != nil {
		for _, g := range info.Description.TyphoonInfo {
			for _, sec := range g.Section {
				haystack += " " + strings.ToLower(sec.TyphoonName) + " " + strings.ToLower(sec.CwaTyphoonName)
			}
		}
	}
	return slices.ContainsFunc(names, func(n string) bool {
		return strings.Contains(haystack, strings.ToLower(n))
	})
}

// --- 6. Earthquakes & Tsunamis ---

type EarthquakesParams struct {
	Scope    string // "significant" (default) or "small_area"
	Lang     string // "zh" (default) or "en"
	Areas    []string
	TimeFrom string
	TimeTo   string
	Limit    int
}

func (c *Client) GetEarthquakes(ctx context.Context, params EarthquakesParams) (EarthquakesOutput, error) {
	scope := strings.ToLower(strings.TrimSpace(params.Scope))
	if scope == "" {
		scope = "significant"
	}
	lang := strings.ToLower(strings.TrimSpace(params.Lang))
	if lang == "" {
		lang = "zh"
	}

	var (
		dataID string
		fetch  func(context.Context, *cwa.EarthquakeOptions) (*cwa.EarthquakeResponse, *http.Response, error)
	)
	switch {
	case scope == "significant" && lang == "zh":
		dataID = cwa.EarthquakeSignificantID
		fetch = c.cwa.Earthquakes.GetSignificantEarthquakes
	case scope == "significant" && lang == "en":
		dataID = cwa.EarthquakeSignificantENID
		fetch = c.cwa.Earthquakes.GetSignificantEarthquakesEN
	case scope == "small_area" && lang == "zh":
		dataID = cwa.EarthquakeSmallAreaID
		fetch = c.cwa.Earthquakes.GetSmallAreaEarthquakes
	case scope == "small_area" && lang == "en":
		dataID = cwa.EarthquakeSmallAreaENID
		fetch = c.cwa.Earthquakes.GetSmallAreaEarthquakesEN
	default:
		return EarthquakesOutput{}, fmt.Errorf("invalid scope %q or lang %q (scope: significant|small_area, lang: zh|en)", params.Scope, params.Lang)
	}

	areas, err := ResolveCounties(params.Areas)
	if err != nil {
		return EarthquakesOutput{}, err
	}
	limit := clampLimit(params.Limit, 10, maxListLimit)
	opts := &cwa.EarthquakeOptions{
		AreaName: areas,
		Sort:     "OriginTime",
		TimeFrom: strings.TrimSpace(params.TimeFrom),
		TimeTo:   strings.TrimSpace(params.TimeTo),
	}

	resp, err := cachedFetch(ctx, c, cacheKey(dataID, opts), ttlAlert, func(ctx context.Context) (*cwa.EarthquakeResponse, error) {
		res, _, err := fetch(ctx, opts)
		if err != nil {
			return nil, c.wrapFetchError("fetch earthquakes", dataID, err)
		}
		if err := checkSuccess(dataID, res.Success); err != nil {
			return nil, err
		}
		return res, nil
	})
	if err != nil {
		return EarthquakesOutput{}, err
	}

	list := make([]EarthquakeSummary, 0, len(resp.Records.Earthquake))
	for _, eq := range resp.Records.Earthquake {
		areasSummary := make([]ShakingAreaSummary, 0, len(eq.Intensity.ShakingArea))
		for _, sa := range eq.Intensity.ShakingArea {
			areasSummary = append(areasSummary, ShakingAreaSummary{
				County:    sa.CountyName,
				AreaDesc:  sa.AreaDesc,
				Intensity: sa.AreaIntensity,
			})
		}
		list = append(list, EarthquakeSummary{
			EarthquakeNo:   eq.EarthquakeNo,
			OriginTime:     eq.EarthquakeInfo.OriginTime,
			ReportType:     eq.ReportType,
			ReportColor:    eq.ReportColor,
			ReportContent:  eq.ReportContent,
			MagnitudeType:  eq.EarthquakeInfo.EarthquakeMagnitude.MagnitudeType,
			Magnitude:      eq.EarthquakeInfo.EarthquakeMagnitude.MagnitudeValue,
			FocalDepthKM:   eq.EarthquakeInfo.FocalDepth,
			Epicenter:      eq.EarthquakeInfo.Epicenter.Location,
			Latitude:       eq.EarthquakeInfo.Epicenter.EpicenterLatitude,
			Longitude:      eq.EarthquakeInfo.Epicenter.EpicenterLongitude,
			MaxIntensities: areasSummary,
			Web:            eq.Web,
		})
	}

	// Sort newest-first before applying limit.
	sort.SliceStable(list, func(i, j int) bool {
		return list[i].OriginTime > list[j].OriginTime
	})

	total := len(list)
	truncated := false
	truncatedHint := ""
	if len(list) > limit {
		list = list[:limit]
		truncated = true
		truncatedHint = "Results limited by limit parameter; narrow by areas or time_from/time_to."
	}

	out := EarthquakesOutput{
		DatasetID:     dataID,
		Scope:         scope,
		Language:      lang,
		RetrievedAt:   c.retrievedAt(),
		Truncated:     truncated,
		TruncatedHint: truncatedHint,
		Total:         total,
		Returned:      len(list),
		Earthquakes:   list,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Earthquakes) },
		func(n int) { out.Earthquakes = out.Earthquakes[:n]; out.Returned = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; narrow by areas, time_from/time_to, or smaller limit."
		},
	)
	return out, nil
}

type TsunamiInfoParams struct {
	Areas    []string
	TimeFrom string
	TimeTo   string
	Limit    int
}

func (c *Client) GetTsunamiInfo(ctx context.Context, params TsunamiInfoParams) (TsunamiInfoOutput, error) {
	// E-A0014-001 AreaName may refer to tsunami coastal forecast zones rather than counties,
	// so only normalize (台 -> 臺, aliases) instead of strictly validating against the 22 counties.
	areas := NormalizeCounties(params.Areas)
	limit := clampLimit(params.Limit, 10, maxListLimit)
	opts := &cwa.TsunamiOptions{
		AreaName: areas,
		Sort:     []string{"OriginTime"},
		TimeFrom: strings.TrimSpace(params.TimeFrom),
		TimeTo:   strings.TrimSpace(params.TimeTo),
	}

	resp, err := cachedFetch(ctx, c, cacheKey(cwa.TsunamiID, opts), ttlAlert, func(ctx context.Context) (*cwa.TsunamiResponse, error) {
		res, _, err := c.cwa.Earthquakes.GetTsunamis(ctx, opts)
		if err != nil {
			return nil, c.wrapFetchError("fetch tsunami info", cwa.TsunamiID, err)
		}
		if err := checkSuccess(cwa.TsunamiID, res.Success); err != nil {
			return nil, err
		}
		return res, nil
	})
	if err != nil {
		return TsunamiInfoOutput{}, err
	}

	reports := make([]TsunamiSummary, 0, len(resp.Records.Tsunami))
	for _, ts := range resp.Records.Tsunami {
		item := TsunamiSummary{
			TsunamiNo:     ts.TsunamiNo,
			ReportNo:      ts.ReportNo,
			ReportType:    ts.ReportType,
			ReportColor:   ts.ReportColor,
			IssueTime:     ts.IssueTime,
			ReportContent: ts.ReportContent,
			Web:           ts.Web,
		}
		if ts.EarthquakeInfo != nil {
			item.OriginTime = ts.EarthquakeInfo.OriginTime
			item.Magnitude = ts.EarthquakeInfo.EarthquakeMagnitude.MagnitudeValue
			item.Epicenter = ts.EarthquakeInfo.Epicenter.Location
		}
		reports = append(reports, item)
	}

	sort.SliceStable(reports, func(i, j int) bool {
		ti := reports[i].OriginTime
		if ti == "" {
			ti = reports[i].IssueTime
		}
		tj := reports[j].OriginTime
		if tj == "" {
			tj = reports[j].IssueTime
		}
		return ti > tj
	})

	total := len(reports)
	truncated := false
	truncatedHint := ""
	if len(reports) > limit {
		reports = reports[:limit]
		truncated = true
		truncatedHint = "Results limited by limit parameter; narrow by areas or time_from/time_to."
	}

	out := TsunamiInfoOutput{
		DatasetID:     cwa.TsunamiID,
		RetrievedAt:   c.retrievedAt(),
		Truncated:     truncated,
		TruncatedHint: truncatedHint,
		Total:         total,
		Returned:      len(reports),
		Reports:       reports,
	}
	fitOutputBudget(c.maxOutputBytes, &out,
		func() int { return len(out.Reports) },
		func(n int) { out.Reports = out.Reports[:n]; out.Returned = n },
		func() {
			out.Truncated = true
			out.TruncatedHint = "Output exceeded size limit; narrow by areas, time_from/time_to, or smaller limit."
		},
	)
	return out, nil
}

func trimSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}
