package accounts

import (
	"errors"
	"image"
	"sync"
	"time"

	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
	"github.com/pquerna/otp/totp"
)

var (
	TwoFactorIssuer            = "Komari Monitor"
	ErrTwoFactorAlreadyEnabled = errors.New("2FA is already enabled; disable it with the current code before setting a new secret")
)

func Generate2Fa() (string, image.Image, error) {
	otp, err := totp.Generate(totp.GenerateOpts{
		Issuer:      TwoFactorIssuer,
		AccountName: "komari",
	})
	if err != nil {
		return "", nil, err
	}
	img, err := otp.Image(250, 250)
	if err != nil {
		return "", nil, err
	}
	return otp.Secret(), img, nil
}

func Enable2Fa(uuid, secret string) error {
	db := dbcore.GetDBInstance()
	// Check and write atomically: concurrent setup requests must never replace
	// an existing factor without verifying that factor first.
	result := db.Model(&models.User{}).Where("uuid = ? AND (two_factor = ? OR two_factor IS NULL)", uuid, "").Update("two_factor", secret)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrTwoFactorAlreadyEnabled
	}
	return nil
}

// ErrTwoFactorLocked is returned while an account is locked after repeated
// wrong codes. A 6-digit code is otherwise guessable by anyone who already
// holds the password or a session.
var ErrTwoFactorLocked = errors.New("too many invalid 2FA codes; try again in a few minutes")

const (
	twoFactorMaxFailures = 5
	twoFactorLockout     = 5 * time.Minute
)

var twoFactorFailures = struct {
	sync.Mutex
	users map[string]twoFactorFailure
}{users: map[string]twoFactorFailure{}}

type twoFactorFailure struct {
	count int
	until time.Time
}

func Verify2Fa(uuid, code string) (bool, error) {
	twoFactorFailures.Lock()
	state := twoFactorFailures.users[uuid]
	twoFactorFailures.Unlock()
	if time.Now().Before(state.until) {
		return false, ErrTwoFactorLocked
	}
	db := dbcore.GetDBInstance()
	var user models.User
	if err := db.Where("uuid = ?", uuid).First(&user).Error; err != nil {
		return false, err
	}
	// 用户未启用2FA时视为校验失败
	valid := user.TwoFactor != "" && totp.Validate(code, user.TwoFactor)
	twoFactorFailures.Lock()
	defer twoFactorFailures.Unlock()
	if valid {
		delete(twoFactorFailures.users, uuid)
		return true, nil
	}
	state = twoFactorFailures.users[uuid]
	if state.count++; state.count >= twoFactorMaxFailures {
		state = twoFactorFailure{until: time.Now().Add(twoFactorLockout)}
	}
	twoFactorFailures.users[uuid] = state
	return false, nil
}

func Disable2Fa(uuid string) error {
	db := dbcore.GetDBInstance()
	return db.Model(&models.User{}).Where("uuid = ?", uuid).Update("two_factor", "").Error
}
