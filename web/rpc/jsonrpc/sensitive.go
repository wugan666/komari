package jsonrpc

import "github.com/komari-monitor/komari/pkg/rpc"

// Interactive sessions need a 2FA step-up (or a live step-up grant) for these
// methods, like admin:exec: each one runs code or changes files on a node or
// on the controller. API keys are governed by their scopes instead.
func init() {
	for _, method := range []string{
		"admin:terminalOpen",
		"admin:fileWrite",
		"admin:fileDelete",
		"admin:fileMove",
		"admin:fileCopy",
		"admin:fileChmod",
		"admin:fileChown",
		"admin:fileCreateTransferToken",
		"admin:setPluginEnabled",
	} {
		rpc.MarkSensitive(method)
	}
}
