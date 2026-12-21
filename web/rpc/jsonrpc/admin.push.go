package jsonrpc

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/komari-monitor/komari/database/auditlog"
	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/internal/push"
	"github.com/komari-monitor/komari/pkg/rpc"
	"gorm.io/gorm/clause"
)

// iOS 客户端的 APNs 推送：凭据配置、设备登记与测试发送。
func init() {
	regMeta("getPushSettings", adminGetPushSettings, rpc.MethodMeta{
		Summary: "Get APNs push settings (the private key is never returned)",
		Returns: "{ enabled, team_id, key_id, bundle_id, has_private_key, device_count }",
	})
	regMeta("setPushSettings", adminSetPushSettings, rpc.MethodMeta{
		Summary: "Update APNs push settings",
		Params: []rpc.ParamMeta{
			{Name: "enabled", Type: "boolean", Description: "Send event notifications to registered iOS devices"},
			{Name: "team_id", Type: "string", Description: "Apple Developer Team ID"},
			{Name: "key_id", Type: "string", Description: "APNs key ID"},
			{Name: "bundle_id", Type: "string", Description: "iOS app bundle ID (APNs topic)"},
			{Name: "private_key", Type: "string", Description: "Content of the .p8 key; omit or leave empty to keep the saved key"},
		},
		Returns: "Same as admin:getPushSettings",
	})
	regMeta("registerPushDevice", adminRegisterPushDevice, rpc.MethodMeta{
		Summary: "Register or refresh an iOS device for APNs push",
		Params: []rpc.ParamMeta{
			{Name: "token", Type: "string", Required: true, Description: "APNs device token (hex)"},
			{Name: "name", Type: "string", Description: "Device name shown in the panel"},
			{Name: "environment", Type: "string", Description: "production (TestFlight/App Store) or development"},
			{Name: "bundle_id", Type: "string", Description: "Bundle ID of the app that registered the token"},
		},
		Returns: "PushDevice",
	})
	regMeta("unregisterPushDevice", adminUnregisterPushDevice, rpc.MethodMeta{
		Summary: "Remove an iOS device from APNs push",
		Params:  []rpc.ParamMeta{{Name: "token", Type: "string", Required: true, Description: "APNs device token"}},
		Returns: "{ removed: boolean }",
	})
	regMeta("listPushDevices", adminListPushDevices, rpc.MethodMeta{
		Summary: "List iOS devices registered for APNs push",
		Returns: "PushDevice[]",
	})
	regMeta("testPush", adminTestPush, rpc.MethodMeta{
		Summary: "Send a test push to one device or to all registered devices",
		Params:  []rpc.ParamMeta{{Name: "token", Type: "string", Description: "Only this device; omit for all"}},
		Returns: "PushResult[]",
	})
	rpc.MarkSensitive("admin:setPushSettings")
}

func pushSettingsView(cfg models.PushConfig) (map[string]any, *rpc.JsonRpcError) {
	var count int64
	if err := dbcore.GetDBInstance().Model(&models.PushDevice{}).Count(&count).Error; err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to count push devices: "+err.Error(), nil)
	}
	return map[string]any{
		"enabled":         cfg.Enabled,
		"team_id":         cfg.TeamID,
		"key_id":          cfg.KeyID,
		"bundle_id":       cfg.BundleID,
		"has_private_key": cfg.PrivateKey != "",
		"device_count":    count,
	}, nil
}

func adminGetPushSettings(_ context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	cfg, err := push.LoadConfig()
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to load push settings: "+err.Error(), nil)
	}
	return pushSettingsView(cfg)
}

func adminSetPushSettings(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		Enabled    *bool   `json:"enabled"`
		TeamID     *string `json:"team_id"`
		KeyID      *string `json:"key_id"`
		BundleID   *string `json:"bundle_id"`
		PrivateKey *string `json:"private_key"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid params: "+err.Error(), nil)
	}
	cfg, err := push.LoadConfig()
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to load push settings: "+err.Error(), nil)
	}
	changed := []string{}
	if params.Enabled != nil {
		cfg.Enabled = *params.Enabled
		changed = append(changed, fmt.Sprintf("enabled=%t", cfg.Enabled))
	}
	if params.TeamID != nil {
		cfg.TeamID = strings.TrimSpace(*params.TeamID)
		changed = append(changed, "team_id="+cfg.TeamID)
	}
	if params.KeyID != nil {
		cfg.KeyID = strings.TrimSpace(*params.KeyID)
		changed = append(changed, "key_id="+cfg.KeyID)
	}
	if params.BundleID != nil {
		cfg.BundleID = strings.TrimSpace(*params.BundleID)
		changed = append(changed, "bundle_id="+cfg.BundleID)
	}
	if params.PrivateKey != nil && strings.TrimSpace(*params.PrivateKey) != "" {
		if _, err := push.ParsePrivateKey(*params.PrivateKey); err != nil {
			return nil, rpc.MakeError(rpc.InvalidParams, err.Error(), nil)
		}
		cfg.PrivateKey = strings.TrimSpace(*params.PrivateKey)
		changed = append(changed, "private_key=(updated)")
	}
	if cfg.Enabled {
		if err := push.Ready(cfg); err != nil {
			return nil, rpc.MakeError(rpc.InvalidParams, err.Error(), nil)
		}
	}
	if err := push.SaveConfig(cfg); err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to save push settings: "+err.Error(), nil)
	}
	actor, ip := auditActor(ctx)
	auditlog.Log(ip, actor, "Update APNs push settings: "+strings.Join(changed, ", "), "info")
	return pushSettingsView(cfg)
}

func adminRegisterPushDevice(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		Token       string `json:"token"`
		Name        string `json:"name"`
		Environment string `json:"environment"`
		BundleID    string `json:"bundle_id"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid params: "+err.Error(), nil)
	}
	token := strings.ToLower(strings.TrimSpace(params.Token))
	if !push.ValidToken(token) {
		return nil, rpc.MakeError(rpc.InvalidParams, "token must be a hex APNs device token", nil)
	}
	env := strings.ToLower(strings.TrimSpace(params.Environment))
	if env == "" {
		env = "production"
	}
	if env != "production" && env != "development" {
		return nil, rpc.MakeError(rpc.InvalidParams, "environment must be production or development", nil)
	}
	name := strings.TrimSpace(params.Name)
	if len([]rune(name)) > 100 {
		name = string([]rune(name)[:100])
	}
	actor, ip := auditActor(ctx)
	now := time.Now()
	device := models.PushDevice{
		Token:       token,
		UserUUID:    actor,
		Name:        name,
		Environment: env,
		BundleID:    strings.TrimSpace(params.BundleID),
		CreatedAt:   now,
		LastSeenAt:  now,
	}
	err := dbcore.GetDBInstance().Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "token"}},
		DoUpdates: clause.AssignmentColumns([]string{"user_uuid", "name", "environment", "bundle_id", "last_seen_at"}),
	}).Create(&device).Error
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to register push device: "+err.Error(), nil)
	}
	auditlog.Log(ip, actor, fmt.Sprintf("Register APNs device: name=%s, env=%s, token=%s", name, env, push.MaskToken(token)), "info")
	return device, nil
}

func adminUnregisterPushDevice(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		Token string `json:"token"`
	}
	if err := req.BindParams(&params); err != nil || strings.TrimSpace(params.Token) == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "token is required", nil)
	}
	token := strings.ToLower(strings.TrimSpace(params.Token))
	result := dbcore.GetDBInstance().Delete(&models.PushDevice{}, "token = ?", token)
	if result.Error != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to remove push device: "+result.Error.Error(), nil)
	}
	if result.RowsAffected > 0 {
		actor, ip := auditActor(ctx)
		auditlog.Log(ip, actor, "Remove APNs device: token="+push.MaskToken(token), "info")
	}
	return map[string]any{"removed": result.RowsAffected > 0}, nil
}

func adminListPushDevices(_ context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	devices := []models.PushDevice{}
	if err := dbcore.GetDBInstance().Order("last_seen_at desc").Find(&devices).Error; err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to list push devices: "+err.Error(), nil)
	}
	return devices, nil
}

func adminTestPush(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		Token string `json:"token"`
	}
	_ = req.BindParams(&params)
	cfg, err := push.LoadConfig()
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to load push settings: "+err.Error(), nil)
	}
	query := dbcore.GetDBInstance().Model(&models.PushDevice{})
	if token := strings.ToLower(strings.TrimSpace(params.Token)); token != "" {
		query = query.Where("token = ?", token)
	}
	var devices []models.PushDevice
	if err := query.Find(&devices).Error; err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to list push devices: "+err.Error(), nil)
	}
	if len(devices) == 0 {
		return nil, rpc.MakeError(rpc.InvalidParams, "No registered push devices", nil)
	}
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	results, err := push.Send(sendCtx, cfg, devices, push.Message{
		Title:    "Komari",
		Body:     "Test notification from Komari / 来自 Komari 的测试推送",
		ThreadID: "test",
	})
	if err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, err.Error(), nil)
	}
	ok := 0
	for _, r := range results {
		if r.OK() {
			ok++
		}
	}
	actor, ip := auditActor(ctx)
	auditlog.Log(ip, actor, fmt.Sprintf("Test APNs push: delivered %d/%d", ok, len(results)), "info")
	for i := range results {
		results[i].Token = push.MaskToken(results[i].Token)
	}
	return results, nil
}
