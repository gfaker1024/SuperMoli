package middleware

import (
	"fmt"
	"net/http"
	"runtime/debug"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/observability"
	"github.com/gin-gonic/gin"
)

func RelayPanicRecover() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				stack := debug.Stack()
				requestID := c.GetString(common.RequestIdKey)
				common.SysLog(common.LogText("panic detected request_id=%s err=%v", requestID, err))
				common.SysLog(common.LogText("stacktrace from panic: %s", string(stack)))
				observability.CapturePanic(c, err, stack)
				c.JSON(http.StatusInternalServerError, gin.H{
					"error": gin.H{
						"message":    fmt.Sprintf("Internal server error (request_id=%s). Please contact support with this request ID.", requestID),
						"type":       "new_api_panic",
						"request_id": requestID,
					},
				})
				c.Abort()
			}
		}()
		c.Next()
	}
}
