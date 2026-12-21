package client

import (
	"crypto/subtle"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/komari-monitor/komari/database/auditlog"
	"github.com/komari-monitor/komari/database/clients"
	"github.com/komari-monitor/komari/internal/config"
	"github.com/komari-monitor/komari/utils"
	"github.com/komari-monitor/komari/web/api"
)

func RegisterClient(c *gin.Context) {
	auth := c.GetHeader("Authorization")
	AutoDiscoveryKey, err := config.GetAs[string](config.AutoDiscoveryKeyKey, "")
	if err != nil {
		api.RespondError(c, 500, "Failed to get AutoDiscovery Key: "+err.Error())
		return
	}
	if len(AutoDiscoveryKey) < 12 || subtle.ConstantTimeCompare([]byte("Bearer "+AutoDiscoveryKey), []byte(auth)) != 1 {
		api.RespondError(c, 403, "Invalid AutoDiscovery Key")
		return
	}
	name := strings.TrimSpace(c.Query("name"))
	if len(name) > 64 {
		name = name[:64]
	}
	if name == "" || !utf8.ValidString(name) {
		name = utils.GenerateRandomString(8)
	}
	name = "Auto-" + name
	uuid, token, err := clients.CreateClientWithName(name)
	if err != nil {
		api.RespondError(c, 500, "Failed to create client: "+err.Error())
		return
	}
	auditlog.Log(c.ClientIP(), "", "Auto-registered client: "+auditlog.FormatClient(name, uuid), "info")
	api.RespondSuccess(c, gin.H{"uuid": uuid, "token": token})
}
