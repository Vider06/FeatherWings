package router

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/mythicalltd/featherwings/networkmanager"
)

// getNetworkManagerStatus returns a read-only host inventory and protected listener registry.
// @Summary Network Manager status
// @Description Returns detected network interfaces, available networking tools, and protected FeatherWings infrastructure listeners. The endpoint does not change host networking.
// @Tags Network
// @Produce json
// @Success 200 {object} networkmanager.Status
// @Failure 503 {object} ErrorResponse
// @Security NodeToken
// @Router /api/network/manager/status [get]
func getNetworkManagerStatus(c *gin.Context) {
	manager := networkmanager.Default()
	if manager == nil {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, ErrorResponse{Error: "network manager is not initialized"})
		return
	}
	status, err := manager.Status(c.Request.Context())
	if err != nil {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, ErrorResponse{Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, status)
}
