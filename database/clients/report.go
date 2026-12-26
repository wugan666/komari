package clients

import (
	"fmt"
	"math"
	"unicode/utf8"

	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
	v2 "github.com/komari-monitor/komari/protocol/v2"
)

func GetClientUUIDByToken(token string) (string, error) {
	var client models.Client
	if err := dbcore.GetDBInstance().Where("token = ?", token).First(&client).Error; err != nil {
		return "", err
	}
	return client.UUID, nil
}

const (
	maxReportMessageBytes = 4096
	maxReportNameBytes    = 256
	maxReportShortBytes   = 64
	maxReportGPUDevices   = 64
)

// truncateUTF8 cuts s to at most n bytes without splitting a UTF-8 sequence.
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// ReportSanitize bounds the free-form parts of an agent report. A compromised
// node could otherwise send megabytes of text or thousands of GPU entries per
// report, all of which is buffered, broadcast to visitors and turned into
// metric series.
func ReportSanitize(report *v2.Report) {
	report.Message = truncateUTF8(report.Message, maxReportMessageBytes)
	report.Method = truncateUTF8(report.Method, maxReportShortBytes)
	report.CPU.Name = truncateUTF8(report.CPU.Name, maxReportNameBytes)
	report.CPU.Arch = truncateUTF8(report.CPU.Arch, maxReportShortBytes)
	if report.GPU != nil {
		if len(report.GPU.DetailedInfo) > maxReportGPUDevices {
			report.GPU.DetailedInfo = report.GPU.DetailedInfo[:maxReportGPUDevices]
		}
		for i := range report.GPU.DetailedInfo {
			report.GPU.DetailedInfo[i].Name = truncateUTF8(report.GPU.DetailedInfo[i].Name, maxReportNameBytes)
		}
	}
}

// ReportVerify 检查上报数据，防止异常数据导致数据库损坏
func ReportVerify(report v2.Report) error {
	if report.CPU.Usage < 0 || report.CPU.Usage > 100 {
		return fmt.Errorf("CPU.Usage must be between 0 and 100")
	}
	if steal := report.CPU.Steal; steal != nil && !(*steal >= 0 && *steal <= 100) {
		return fmt.Errorf("CPU.Steal must be between 0 and 100")
	}

	if report.Load.Load1 < 0 || report.Load.Load1 > 1000 {
		return fmt.Errorf("Load.Load1 must be non-negative, got %.2f", report.Load.Load1)
	}

	checkFloat64 := func(name string, val float64) error {
		if val > math.MaxFloat64-1 || val < -math.MaxFloat64+1 {
			return fmt.Errorf("%s value exceeds float64 range: %g", name, val)
		}
		return nil
	}

	// [float64] 防止数据溢出
	if err := checkFloat64("CPU.Usage", report.CPU.Usage); err != nil {
		return err
	}
	if err := checkFloat64("Load.Load1", report.Load.Load1); err != nil {
		return err
	}

	checkInt64 := func(name string, val int64) error {
		if val < 0 {
			return fmt.Errorf("%s must be non-negative, got %d", name, val)
		}
		if val > math.MaxInt64-1 {
			return fmt.Errorf("%s exceeds int64 max limit: %d", name, val)
		}
		return nil
	}

	// [int64] 防止数据溢出
	if err := checkInt64("Ram.Used", report.Ram.Used); err != nil {
		return err
	}
	if err := checkInt64("Ram.Total", report.Ram.Total); err != nil {
		return err
	}
	if err := checkInt64("Swap.Used", report.Swap.Used); err != nil {
		return err
	}
	if err := checkInt64("Swap.Total", report.Swap.Total); err != nil {
		return err
	}
	if err := checkInt64("Disk.Used", report.Disk.Used); err != nil {
		return err
	}
	if err := checkInt64("Disk.Total", report.Disk.Total); err != nil {
		return err
	}
	if err := checkInt64("Network.Up", report.Network.Up); err != nil {
		return err
	}
	if err := checkInt64("Network.Down", report.Network.Down); err != nil {
		return err
	}
	if err := checkInt64("Network.TotalUp", report.Network.TotalUp); err != nil {
		return err
	}
	if err := checkInt64("Network.TotalDown", report.Network.TotalDown); err != nil {
		return err
	}
	// 拒绝所有负数 Int
	if report.Process < 0 {
		return fmt.Errorf("Process must be non-negative: %d", report.Process)
	}
	if report.Connections.TCP < 0 {
		return fmt.Errorf("Connections.TCP must be non-negative: %d", report.Connections.TCP)
	}
	if report.Connections.UDP < 0 {
		return fmt.Errorf("Connections.UDP must be non-negative: %d", report.Connections.UDP)
	}
	return nil
}
