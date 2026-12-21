package models

import "time"

// PushDevice 是登记了 APNs 推送的 iOS 设备（Komari iOS 客户端登录后上报）。
type PushDevice struct {
	Token       string    `json:"token" gorm:"type:varchar(200);primaryKey"`
	UserUUID    string    `json:"user_uuid" gorm:"type:varchar(64);index"`
	Name        string    `json:"name" gorm:"type:varchar(100)"`
	Environment string    `json:"environment" gorm:"type:varchar(16)"` // production / development
	BundleID    string    `json:"bundle_id" gorm:"type:varchar(200)"`
	CreatedAt   time.Time `json:"created_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

// PushConfig 保存 APNs 凭据，只有一行（ID=1）。单独建表而不放进通用设置，
// 这样 admin:getSettings 不会把私钥返回给前端。
type PushConfig struct {
	ID         uint      `json:"-" gorm:"primaryKey"`
	Enabled    bool      `json:"enabled"`
	TeamID     string    `json:"team_id" gorm:"type:varchar(20)"`
	KeyID      string    `json:"key_id" gorm:"type:varchar(20)"`
	BundleID   string    `json:"bundle_id" gorm:"type:varchar(200)"`
	PrivateKey string    `json:"-" gorm:"type:text"`
	UpdatedAt  time.Time `json:"updated_at"`
}
