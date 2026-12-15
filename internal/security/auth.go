package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const maxTimestampSkew = 5 * time.Minute

// SignHMAC generates a hex-encoded HMAC-SHA256 signature over "<timestamp>\n<method>\n<path>".
func SignHMAC(secret, timestamp, method, path string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("\n"))
	mac.Write([]byte(strings.ToUpper(method)))
	mac.Write([]byte("\n"))
	mac.Write([]byte(path))
	return hex.EncodeToString(mac.Sum(nil))
}

// AuthMiddleware enforces optional API_SECRET authentication via either:
//   - X-API-Key header (or api_key query param), or
//   - HMAC-SHA256 signature using X-Timestamp + X-Signature headers (or ts + sig query params).
func AuthMiddleware(secret string) gin.HandlerFunc {
	secret = strings.TrimSpace(secret)
	return func(c *gin.Context) {
		if secret == "" {
			c.Next()
			return
		}

		// 1. Direct API Key check (constant-time)
		apiKey := strings.TrimSpace(c.GetHeader("X-API-Key"))
		if apiKey == "" {
			apiKey = strings.TrimSpace(c.Query("api_key"))
		}
		if apiKey != "" && subtle.ConstantTimeCompare([]byte(apiKey), []byte(secret)) == 1 {
			c.Next()
			return
		}

		// 2. Expiring HMAC-SHA256 check
		tsStr := strings.TrimSpace(c.GetHeader("X-Timestamp"))
		sig := strings.TrimSpace(c.GetHeader("X-Signature"))
		if tsStr == "" {
			tsStr = strings.TrimSpace(c.Query("ts"))
		}
		if sig == "" {
			sig = strings.TrimSpace(c.Query("sig"))
		}

		if tsStr != "" && sig != "" {
			if verifyHMAC(secret, tsStr, sig, c.Request.Method, c.Request.URL.Path, time.Now()) {
				c.Next()
				return
			}
		}

		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
			"error": "unauthorized: valid X-API-Key or HMAC signature required",
		})
	}
}

func verifyHMAC(secret, tsStr, sig, method, path string, now time.Time) bool {
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return false
	}
	reqTime := time.Unix(ts, 0)
	diff := now.Sub(reqTime)
	if diff < 0 {
		diff = -diff
	}
	if diff > maxTimestampSkew {
		return false
	}
	expected := SignHMAC(secret, tsStr, method, path)
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(sig)), []byte(expected)) == 1
}
