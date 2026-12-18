package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime settings loaded from environment variables.
type Config struct {
	Port                 string
	CtxPath              string
	GotenbergURL         string
	GotenbergTimeout     time.Duration
	CacheDir             string
	CacheTTL             time.Duration
	CacheMaxSizeMB       int64
	CacheCleanupInterval time.Duration
	MaxUploadSizeMB      int64
	ConvertConcurrency   int
	MaxArchiveEntries    int
	MaxArchiveEntryMB    int64
	MaxArchiveTotalMB    int64
	EnableURLFetch       bool
	URLAllowHosts        []string
	URLAllowPrivate      bool
	APISecret            string
	EnableUploadUI       bool
	DefaultWatermark     string
	EnableDWGPlugin      bool
	CORSAllowOrigin      string
	EnableOCR            bool
	OCRLangs             string
	OCRDPI               int
	OCRConcurrency       int
	OCRMaxPages          int
}

// Load reads configuration from environment variables with low-memory defaults.
func Load() *Config {
	timeout := getEnvDuration("GOTENBERG_TIMEOUT", getEnvDuration("API_TIMEOUT", 180*time.Second))
	return &Config{
		Port:                 getEnv("PREVIEW_PORT", "8080"),
		CtxPath:              normalizeCtxPath(getEnv("CTX_PATH", "")),
		GotenbergURL:         strings.TrimRight(getEnv("GOTENBERG_URL", "http://127.0.0.1:3000"), "/"),
		GotenbergTimeout:     timeout,
		CacheDir:             getEnv("CACHE_DIR", "/data/cache"),
		CacheTTL:             getEnvDuration("CACHE_TTL", 72*time.Hour),
		CacheMaxSizeMB:       getEnvInt64("CACHE_MAX_SIZE_MB", 12288),
		CacheCleanupInterval: getEnvDuration("CACHE_CLEANUP_INTERVAL", 10*time.Minute),
		MaxUploadSizeMB:      getEnvInt64("MAX_UPLOAD_SIZE_MB", 1024),
		ConvertConcurrency:   int(getEnvInt64("CONVERT_CONCURRENCY", 2)),
		MaxArchiveEntries:    int(getEnvInt64("MAX_ARCHIVE_ENTRIES", 2000)),
		MaxArchiveEntryMB:    getEnvInt64("MAX_ARCHIVE_ENTRY_SIZE_MB", 300),
		MaxArchiveTotalMB:    getEnvInt64("MAX_ARCHIVE_TOTAL_SIZE_MB", 1024),
		EnableURLFetch:       getEnvBool("ENABLE_URL_FETCH", false),
		URLAllowHosts:        parseCSV(getEnv("URL_ALLOW_HOSTS", "")),
		URLAllowPrivate:      getEnvBool("URL_ALLOW_PRIVATE", false),
		APISecret:            strings.TrimSpace(os.Getenv("API_SECRET")),
		EnableUploadUI:       getEnvBool("ENABLE_UPLOAD_UI", true),
		DefaultWatermark:     strings.TrimSpace(os.Getenv("DEFAULT_WATERMARK")),
		EnableDWGPlugin:      getEnvBool("ENABLE_DWG_PLUGIN", false),
		CORSAllowOrigin:      getEnv("CORS_ALLOW_ORIGIN", ""),
		EnableOCR:            getEnvBool("ENABLE_OCR", true),
		OCRLangs:             getEnv("OCR_LANGS", "chi_sim+eng"),
		OCRDPI:               int(getEnvInt64("OCR_DPI", 150)),
		OCRConcurrency:       int(getEnvInt64("OCR_CONCURRENCY", 1)),
		OCRMaxPages:          int(getEnvInt64("OCR_MAX_PAGES", 200)),
	}
}

func (c *Config) MaxUploadBytes() int64 {
	if c.MaxUploadSizeMB <= 0 {
		return 1024 * 1024 * 1024
	}
	return c.MaxUploadSizeMB * 1024 * 1024
}

func (c *Config) MaxArchiveEntryBytes() int64 {
	if c.MaxArchiveEntryMB <= 0 {
		return 300 * 1024 * 1024
	}
	return c.MaxArchiveEntryMB * 1024 * 1024
}

func (c *Config) MaxArchiveTotalBytes() int64 {
	if c.MaxArchiveTotalMB <= 0 {
		return 1024 * 1024 * 1024
	}
	return c.MaxArchiveTotalMB * 1024 * 1024
}

func (c *Config) CacheMaxBytes() int64 {
	if c.CacheMaxSizeMB <= 0 {
		return 2048 * 1024 * 1024
	}
	return c.CacheMaxSizeMB * 1024 * 1024
}

func normalizeCtxPath(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimRight(v, "/")
	if v == "" {
		return ""
	}
	if !strings.HasPrefix(v, "/") {
		v = "/" + v
	}
	return v
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt64(key string, fallback int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvBool(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func parseCSV(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.ToLower(strings.TrimSpace(p)); s != "" {
			out = append(out, s)
		}
	}
	return out
}
