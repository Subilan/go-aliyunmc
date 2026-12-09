package mid

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Subilan/go-aliyunmc/internal/common/context_util"
	"github.com/Subilan/go-aliyunmc/internal/common/store/models"

	"github.com/gin-gonic/gin"
)

func TestWhitelistedReturnsAccurateReasonForUnboundUser(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(context_util.UserKey, &models.User{})
		c.Next()
	})
	router.GET("/stats", Whitelisted(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/stats", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusForbidden, recorder.Body.String())
	}

	var body struct {
		Details string `json:"details"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Details != "你尚未绑定白名单，无法使用此功能" {
		t.Fatalf("details = %q", body.Details)
	}
}
