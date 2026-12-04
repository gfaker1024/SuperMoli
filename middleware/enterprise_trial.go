package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func enforceEnterpriseTrial(c *gin.Context, userId int) bool {
	path := c.Request.URL.Path
	if c.Request.Method == http.MethodGet && (path == "/v1/models" || strings.HasPrefix(path, "/v1/models/") || path == "/v1beta/models" || path == "/v1beta/openai/models") {
		return true
	}
	trial, err := model.ValidateEnterpriseTrialAccess(userId)
	if err != nil {
		status, message := http.StatusServiceUnavailable, i18n.MsgDatabaseError
		if errors.Is(err, model.ErrEnterpriseTrialDenied) {
			status, message = http.StatusForbidden, i18n.MsgDistributorGroupAccessDenied
		}
		abortWithOpenAiMessage(c, status, i18n.T(c, message))
		return false
	}
	if trial == nil {
		return true
	}
	if c.Request.Method != http.MethodPost || (path != "/v1/chat/completions" && path != "/v1/completions" && path != "/v1/responses" && path != "/pg/chat/completions") {
		abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorGroupAccessDenied))
		return false
	}
	common.SetContextKey(c, constant.ContextKeyEnterpriseTrial, trial)
	return true
}

func EnterpriseTrialSessionOnly(c *gin.Context) {
	if _, ok := GetSessionAuthIdentity(c); !ok {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	c.Next()
}
