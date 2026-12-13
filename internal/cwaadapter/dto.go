package cwaadapter

import cwa "github.com/minchao/go-cwa"

// --- Forecast DTOs ---

type Forecast36hOutput struct {
	DatasetID     string              `json:"dataset_id"`
	Description   string              `json:"description,omitempty"`
	RetrievedAt   string              `json:"retrieved_at"`
	Truncated     bool                `json:"truncated,omitempty"`
	TruncatedHint string              `json:"truncated_hint,omitempty"`
	Count         int                 `json:"count"`
	Locations     []CountyForecast36h `json:"locations"`
}

type CountyForecast36h struct {
	County   string               `json:"county"`
	Elements []Forecast36hElement `json:"elements"`
}

type Forecast36hElement struct {
	Name    string              `json:"name"`
	Periods []Forecast36hPeriod `json:"periods"`
}

type Forecast36hPeriod struct {
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
	Value     string `json:"value"`
	Unit      string `json:"unit,omitempty"`
}

type TownshipForecastOutput struct {
	DatasetIDs    []string                 `json:"dataset_ids"`
	Range         string                   `json:"range"`
	RetrievedAt   string                   `json:"retrieved_at"`
	Note          string                   `json:"note,omitempty"`
	Truncated     bool                     `json:"truncated,omitempty"`
	TruncatedHint string                   `json:"truncated_hint,omitempty"`
	Count         int                      `json:"count"`
	Counties      []TownshipCountyForecast `json:"counties"`
}

type TownshipCountyForecast struct {
	County      string                    `json:"county,omitempty"`
	DatasetID   string                    `json:"dataset_id,omitempty"`
	Description string                    `json:"description,omitempty"`
	Townships   []TownshipForecastSummary `json:"townships"`
}

type TownshipForecastSummary struct {
	Township  string                    `json:"township"`
	Latitude  string                    `json:"latitude,omitempty"`
	Longitude string                    `json:"longitude,omitempty"`
	Elements  []TownshipForecastElement `json:"elements"`
}

type TownshipForecastElement struct {
	Name    string                   `json:"name"`
	Periods []TownshipForecastPeriod `json:"periods"`
}

type TownshipForecastPeriod struct {
	DataTime  string            `json:"data_time,omitempty"`
	StartTime string            `json:"start_time,omitempty"`
	EndTime   string            `json:"end_time,omitempty"`
	Values    map[string]string `json:"values"`
}

// --- Observation DTOs ---

type StationWeatherOutput struct {
	DatasetID     string                  `json:"dataset_id"`
	Source        string                  `json:"source"`
	RetrievedAt   string                  `json:"retrieved_at"`
	Truncated     bool                    `json:"truncated,omitempty"`
	TruncatedHint string                  `json:"truncated_hint,omitempty"`
	Total         int                     `json:"total_matched"`
	Returned      int                     `json:"returned"`
	Stations      []StationWeatherSummary `json:"stations"`
}

type StationWeatherSummary struct {
	StationID        string   `json:"station_id"`
	StationName      string   `json:"station_name"`
	County           string   `json:"county,omitempty"`
	Town             string   `json:"town,omitempty"`
	AltitudeM        *float64 `json:"altitude_m"`
	ObservedAt       string   `json:"observed_at"`
	Weather          string   `json:"weather,omitempty"`
	AirTemperatureC  *float64 `json:"air_temperature_c"`
	RelativeHumidity *float64 `json:"relative_humidity_pct"`
	WindDirectionDeg *float64 `json:"wind_direction_deg"`
	WindSpeedMPS     *float64 `json:"wind_speed_mps"`
	PeakGustSpeedMPS *float64 `json:"peak_gust_speed_mps"`
	AirPressureHPa   *float64 `json:"air_pressure_hpa"`
	PrecipitationMM  *float64 `json:"precipitation_mm"`
	UVIndex          *float64 `json:"uv_index"`
	Visibility       string   `json:"visibility,omitempty"`
	DailyHighTempC   *float64 `json:"daily_high_temp_c"`
	DailyLowTempC    *float64 `json:"daily_low_temp_c"`
}

type StationRainfallOutput struct {
	DatasetID     string                   `json:"dataset_id"`
	RetrievedAt   string                   `json:"retrieved_at"`
	Truncated     bool                     `json:"truncated,omitempty"`
	TruncatedHint string                   `json:"truncated_hint,omitempty"`
	Total         int                      `json:"total_matched"`
	Returned      int                      `json:"returned"`
	Stations      []StationRainfallSummary `json:"stations"`
}

type StationRainfallSummary struct {
	StationID   string   `json:"station_id"`
	StationName string   `json:"station_name"`
	County      string   `json:"county,omitempty"`
	Town        string   `json:"town,omitempty"`
	Maintainer  string   `json:"maintainer,omitempty"`
	ObservedAt  string   `json:"observed_at"`
	NowMM       *float64 `json:"now_mm"`
	Past10MinMM *float64 `json:"past_10min_mm"`
	Past1HrMM   *float64 `json:"past_1hr_mm"`
	Past3HrMM   *float64 `json:"past_3hr_mm"`
	Past6HrMM   *float64 `json:"past_6hr_mm"`
	Past12HrMM  *float64 `json:"past_12hr_mm"`
	Past24HrMM  *float64 `json:"past_24hr_mm"`
	Past2DaysMM *float64 `json:"past_2days_mm"`
	Past3DaysMM *float64 `json:"past_3days_mm"`
}

// --- Station Search DTOs ---

type SearchStationsOutput struct {
	RetrievedAt   string                  `json:"retrieved_at"`
	Truncated     bool                    `json:"truncated,omitempty"`
	TruncatedHint string                  `json:"truncated_hint,omitempty"`
	Total         int                     `json:"total_matched"`
	Returned      int                     `json:"returned"`
	Stations      []WeatherStationSummary `json:"stations"`
}

type WeatherStationSummary struct {
	StationID     string `json:"station_id"`
	StationName   string `json:"station_name"`
	StationNameEN string `json:"station_name_en,omitempty"`
	Type          string `json:"type"`
	County        string `json:"county,omitempty"`
	Address       string `json:"address,omitempty"`
	AltitudeM     string `json:"altitude_m,omitempty"`
	Latitude      string `json:"latitude,omitempty"`
	Longitude     string `json:"longitude,omitempty"`
	Status        string `json:"status,omitempty"`
}

// --- Warning & Advisory DTOs ---

type WeatherWarningsOutput struct {
	DatasetIDs     []string                 `json:"dataset_ids"`
	RetrievedAt    string                   `json:"retrieved_at"`
	Truncated      bool                     `json:"truncated,omitempty"`
	TruncatedHint  string                   `json:"truncated_hint,omitempty"`
	CountyWarnings []CountyWarningSummary   `json:"county_warnings"`
	Bulletins      []WarningBulletinSummary `json:"bulletins,omitempty"`
}

type CountyWarningSummary struct {
	County  string          `json:"county"`
	Hazards []HazardSummary `json:"hazards"`
}

type HazardSummary struct {
	Phenomena    string `json:"phenomena"`
	Significance string `json:"significance"`
	StartTime    string `json:"start_time,omitempty"`
	EndTime      string `json:"end_time,omitempty"`
}

type WarningBulletinSummary struct {
	Description   string   `json:"description"`
	IssueTime     string   `json:"issue_time,omitempty"`
	ValidFrom     string   `json:"valid_from,omitempty"`
	ValidUntil    string   `json:"valid_until,omitempty"`
	Phenomena     []string `json:"phenomena,omitempty"`
	AffectedAreas []string `json:"affected_areas,omitempty"`
	Content       string   `json:"content"`
}

type WeatherAdvisoriesOutput struct {
	DatasetID     string               `json:"dataset_id"`
	Type          string               `json:"type"`
	RetrievedAt   string               `json:"retrieved_at"`
	Note          string               `json:"note,omitempty"`
	Truncated     bool                 `json:"truncated,omitempty"`
	TruncatedHint string               `json:"truncated_hint,omitempty"`
	Count         int                  `json:"count"`
	Advisories    []CAPAdvisorySummary `json:"advisories"`
}

type CAPAdvisorySummary struct {
	Event         string   `json:"event,omitempty"`
	Severity      string   `json:"severity,omitempty"`
	Urgency       string   `json:"urgency,omitempty"`
	Effective     string   `json:"effective,omitempty"`
	Expires       string   `json:"expires,omitempty"`
	Headline      string   `json:"headline,omitempty"`
	Description   string   `json:"description,omitempty"`
	Instruction   string   `json:"instruction,omitempty"`
	AffectedAreas []string `json:"affected_areas,omitempty"`
	Web           string   `json:"web,omitempty"`
}

// --- Typhoon DTOs ---

type TyphoonInfoOutput struct {
	DatasetIDs    []string                `json:"dataset_ids"`
	RetrievedAt   string                  `json:"retrieved_at"`
	Truncated     bool                    `json:"truncated,omitempty"`
	TruncatedHint string                  `json:"truncated_hint,omitempty"`
	Warnings      []TyphoonWarningSummary `json:"warnings"`
	Tracks        []TyphoonTrackSummary   `json:"tracks,omitempty"`
}

type TyphoonWarningSummary struct {
	Headline      string                   `json:"headline,omitempty"`
	Event         string                   `json:"event,omitempty"`
	Severity      string                   `json:"severity,omitempty"`
	Effective     string                   `json:"effective,omitempty"`
	Expires       string                   `json:"expires,omitempty"`
	AffectedAreas []string                 `json:"affected_areas,omitempty"`
	Sections      []cwa.TyphoonTextSection `json:"sections,omitempty"`
	Instruction   string                   `json:"instruction,omitempty"`
	Web           string                   `json:"web,omitempty"`
}

type TyphoonTrackSummary struct {
	Year           string                   `json:"year,omitempty"`
	TyphoonName    string                   `json:"typhoon_name,omitempty"`
	CwaTyphoonName string                   `json:"cwa_typhoon_name,omitempty"`
	CwaTdNo        string                   `json:"cwa_td_no,omitempty"`
	CwaTyNo        string                   `json:"cwa_ty_no,omitempty"`
	AnalysisFixes  []cwa.TropicalCycloneFix `json:"analysis_fixes,omitempty"`
	ForecastFixes  []cwa.TropicalCycloneFix `json:"forecast_fixes,omitempty"`
}

// --- Earthquake & Tsunami DTOs ---

type EarthquakesOutput struct {
	DatasetID     string              `json:"dataset_id"`
	Scope         string              `json:"scope"`
	Language      string              `json:"language"`
	RetrievedAt   string              `json:"retrieved_at"`
	Truncated     bool                `json:"truncated,omitempty"`
	TruncatedHint string              `json:"truncated_hint,omitempty"`
	Total         int                 `json:"total_matched"`
	Returned      int                 `json:"returned"`
	Earthquakes   []EarthquakeSummary `json:"earthquakes"`
}

type EarthquakeSummary struct {
	EarthquakeNo   int                  `json:"earthquake_no"`
	OriginTime     string               `json:"origin_time"`
	ReportType     string               `json:"report_type,omitempty"`
	ReportColor    string               `json:"report_color,omitempty"`
	ReportContent  string               `json:"report_content"`
	MagnitudeType  string               `json:"magnitude_type,omitempty"`
	Magnitude      float64              `json:"magnitude"`
	FocalDepthKM   float64              `json:"focal_depth_km"`
	Epicenter      string               `json:"epicenter"`
	Latitude       float64              `json:"latitude"`
	Longitude      float64              `json:"longitude"`
	MaxIntensities []ShakingAreaSummary `json:"max_intensities,omitempty"`
	Web            string               `json:"web,omitempty"`
}

type ShakingAreaSummary struct {
	County    string `json:"county,omitempty"`
	AreaDesc  string `json:"area_desc,omitempty"`
	Intensity string `json:"intensity"`
}

type TsunamiInfoOutput struct {
	DatasetID     string           `json:"dataset_id"`
	RetrievedAt   string           `json:"retrieved_at"`
	Truncated     bool             `json:"truncated,omitempty"`
	TruncatedHint string           `json:"truncated_hint,omitempty"`
	Total         int              `json:"total_matched"`
	Returned      int              `json:"returned"`
	Reports       []TsunamiSummary `json:"reports"`
}

type TsunamiSummary struct {
	TsunamiNo     int     `json:"tsunami_no"`
	ReportNo      string  `json:"report_no,omitempty"`
	ReportType    string  `json:"report_type,omitempty"`
	ReportColor   string  `json:"report_color,omitempty"`
	IssueTime     string  `json:"issue_time,omitempty"`
	OriginTime    string  `json:"origin_time,omitempty"`
	Magnitude     float64 `json:"magnitude,omitempty"`
	Epicenter     string  `json:"epicenter,omitempty"`
	ReportContent string  `json:"report_content,omitempty"`
	Web           string  `json:"web,omitempty"`
}

// --- Marine & Tide DTOs ---

type TideForecastOutput struct {
	DatasetID     string                `json:"dataset_id"`
	RetrievedAt   string                `json:"retrieved_at"`
	Note          string                `json:"note,omitempty"`
	Truncated     bool                  `json:"truncated,omitempty"`
	TruncatedHint string                `json:"truncated_hint,omitempty"`
	Count         int                   `json:"count"`
	Locations     []TideLocationSummary `json:"locations"`
}

type TideLocationSummary struct {
	LocationID   string             `json:"location_id"`
	LocationName string             `json:"location_name"`
	Latitude     string             `json:"latitude,omitempty"`
	Longitude    string             `json:"longitude,omitempty"`
	Days         []TideDailySummary `json:"days"`
}

type TideDailySummary struct {
	Date      string             `json:"date"`
	LunarDate string             `json:"lunar_date,omitempty"`
	TideRange string             `json:"tide_range,omitempty"`
	Events    []TideEventSummary `json:"events"`
}

type TideEventSummary struct {
	DateTime        string `json:"date_time"`
	Tide            string `json:"tide"`
	AboveTWVDCM     string `json:"above_twvd_cm,omitempty"`
	AboveLocalMSLCM int    `json:"above_local_msl_cm,omitempty"`
}

type MarineObservationsOutput struct {
	DatasetID     string                 `json:"dataset_id"`
	Range         string                 `json:"range"`
	RetrievedAt   string                 `json:"retrieved_at"`
	Truncated     bool                   `json:"truncated,omitempty"`
	TruncatedHint string                 `json:"truncated_hint,omitempty"`
	Count         int                    `json:"count"`
	Stations      []MarineStationSummary `json:"stations"`
}

type MarineStationSummary struct {
	StationID    string           `json:"station_id"`
	Observations []MarineObsPoint `json:"observations"`
}

type MarineObsPoint struct {
	DateTime        string   `json:"date_time"`
	TideHeight      *float64 `json:"tide_height"`
	SeaTemperatureC *float64 `json:"sea_temperature_c"`
	AirTemperatureC *float64 `json:"air_temperature_c"`
	WaveHeightM     *float64 `json:"wave_height_m"`
	WaveDirection   string   `json:"wave_direction,omitempty"`
	WavePeriodS     *float64 `json:"wave_period_s"`
	WindSpeedMPS    *float64 `json:"wind_speed_mps"`
	WindDirection   string   `json:"wind_direction,omitempty"`
}

// --- Environment DTOs (UV & Ozone) ---

type UVIndexOutput struct {
	DatasetID     string           `json:"dataset_id"`
	Date          string           `json:"date"`
	RetrievedAt   string           `json:"retrieved_at"`
	Truncated     bool             `json:"truncated,omitempty"`
	TruncatedHint string           `json:"truncated_hint,omitempty"`
	Total         int              `json:"total_matched"`
	Returned      int              `json:"returned"`
	Stations      []UVStationEntry `json:"stations"`
}

type UVStationEntry struct {
	StationID   string   `json:"station_id"`
	StationName string   `json:"station_name,omitempty"`
	County      string   `json:"county,omitempty"`
	UVIndex     *float64 `json:"uv_index"`
}

type OzoneOutput struct {
	DatasetID     string             `json:"dataset_id"`
	Description   string             `json:"description,omitempty"`
	StationName   string             `json:"station_name"`
	RetrievedAt   string             `json:"retrieved_at"`
	Truncated     bool               `json:"truncated,omitempty"`
	TruncatedHint string             `json:"truncated_hint,omitempty"`
	Series        []OzoneSeriesEntry `json:"series"`
}

type OzoneSeriesEntry struct {
	ElementName string          `json:"element_name"`
	Points      []cwa.OzoneTime `json:"points"`
}

// --- Health Weather DTOs ---

type HealthWeatherOutput struct {
	DatasetID     string                `json:"dataset_id"`
	IndexType     string                `json:"index_type"`
	Description   string                `json:"description,omitempty"`
	RetrievedAt   string                `json:"retrieved_at"`
	Truncated     bool                  `json:"truncated,omitempty"`
	TruncatedHint string                `json:"truncated_hint,omitempty"`
	Count         int                   `json:"count"`
	Counties      []HealthCountySummary `json:"counties"`
}

type HealthCountySummary struct {
	County    string              `json:"county"`
	Townships []HealthTownSummary `json:"townships"`
}

type HealthTownSummary struct {
	Township string                `json:"township"`
	Periods  []HealthPeriodSummary `json:"periods"`
}

type HealthPeriodSummary struct {
	StartTime string `json:"start_time,omitempty"`
	EndTime   string `json:"end_time,omitempty"`
	IssueTime string `json:"issue_time,omitempty"`
	Index     *int   `json:"index,omitempty"`
	Warning   string `json:"warning,omitempty"`
	MaxTempC  *int   `json:"max_temp_c,omitempty"`
	MinTempC  *int   `json:"min_temp_c,omitempty"`
}

// --- Astronomy DTOs ---

type AstronomyTimesOutput struct {
	DatasetID     string                   `json:"dataset_id"`
	Body          string                   `json:"body"`
	RetrievedAt   string                   `json:"retrieved_at"`
	Truncated     bool                     `json:"truncated,omitempty"`
	TruncatedHint string                   `json:"truncated_hint,omitempty"`
	Count         int                      `json:"count"`
	Locations     []AstronomyCountySummary `json:"locations"`
}

type AstronomyCountySummary struct {
	County string                `json:"county"`
	Days   []AstronomyDaySummary `json:"days"`
}

type AstronomyDaySummary struct {
	Date               string `json:"date"`
	RiseTime           string `json:"rise_time,omitempty"`
	RiseAzimuth        string `json:"rise_azimuth,omitempty"`
	TransitTime        string `json:"transit_time,omitempty"`
	TransitAltitude    string `json:"transit_altitude,omitempty"`
	SetTime            string `json:"set_time,omitempty"`
	SetAzimuth         string `json:"set_azimuth,omitempty"`
	BeginCivilTwilight string `json:"begin_civil_twilight,omitempty"`
	EndCivilTwilight   string `json:"end_civil_twilight,omitempty"`
}

// --- Climate DTOs ---

type ClimateObsOutput struct {
	DatasetID     string              `json:"dataset_id"`
	Dataset       string              `json:"dataset"`
	RetrievedAt   string              `json:"retrieved_at"`
	Truncated     bool                `json:"truncated,omitempty"`
	TruncatedHint string              `json:"truncated_hint,omitempty"`
	Count         int                 `json:"count"`
	Stations      []ClimateStationObs `json:"stations"`
}

type ClimateStationObs struct {
	StationID        string                          `json:"station_id"`
	StationName      string                          `json:"station_name"`
	StationNameEN    string                          `json:"station_name_en,omitempty"`
	HourlyObs        []cwa.Climate30DayObsTime       `json:"hourly_obs,omitempty"`
	DailyTempStats   []cwa.ClimateDailyTemp          `json:"daily_temp_stats,omitempty"`
	DailyRainfall    []cwa.ClimateDailyRainfallTime  `json:"daily_rainfall,omitempty"`
	MonthlyRainStats []cwa.ClimateMonthlyPrecipTotal `json:"monthly_rain_stats,omitempty"`
}

type ClimateMonthlyAvgOutput struct {
	DatasetID     string                          `json:"dataset_id"`
	RetrievedAt   string                          `json:"retrieved_at"`
	Truncated     bool                            `json:"truncated,omitempty"`
	TruncatedHint string                          `json:"truncated_hint,omitempty"`
	Count         int                             `json:"count"`
	Stations      []cwa.ClimateMonthlyAvgLocation `json:"stations"`
}

// --- Raw Datastore DTO ---

type DatastoreQueryOutput struct {
	DatasetID   string `json:"dataset_id"`
	RetrievedAt string `json:"retrieved_at"`
	TotalSize   int    `json:"total_bytes"`
	Data        any    `json:"data"`
}
