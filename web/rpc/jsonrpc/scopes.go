package jsonrpc

import "github.com/komari-monitor/komari/pkg/rpc"

func init() {
	registerScopes(rpc.ScopeNodesRead,
		"admin:listClients",
		"admin:getClient",
		"admin:getClientTraffic",
		"admin:getAgentConflicts",
	)
	registerScopes(rpc.ScopeNodesWrite,
		"admin:addClient",
		"admin:editClient",
		"admin:removeClient",
		"admin:orderClients",
		"admin:getClientToken",
		"admin:clearRecords",
		"admin:clearAllRecords",
		"admin:updateClientTrafficConfig",
		"admin:calibrateClientTraffic",
		"admin:resetClientTrafficCycle",
		"admin:switchAgentVersion",
		"admin:getAgentStartupConfig",
		"admin:probeReturnRoute",
	)
	registerScopes(rpc.ScopeTasksRead,
		"admin:getAllPingTasks",
		"admin:getTasks",
		"admin:getTaskById",
		"admin:getTasksByClientId",
		"admin:getTaskResultsByTaskId",
		"admin:getSpecificTaskResult",
	)
	registerScopes(rpc.ScopeTasksWrite,
		"admin:addPingTask",
		"admin:editPingTask",
		"admin:deletePingTask",
		"admin:orderPingTask",
	)
	registerScopes(rpc.ScopeExecRun,
		"admin:exec",
	)
	registerScopes(rpc.ScopeTerminalAccess,
		"admin:listRecoverableTerminalSessions",
		"admin:terminateTerminalSessions",
		"admin:terminalOpen",
		"admin:terminalInput",
		"admin:terminalRead",
		"admin:terminalClose",
		"admin:terminalList",
		"admin:fileList",
		"admin:fileListRoots",
		"admin:fileStat",
		"admin:fileRead",
		"admin:fileWrite",
		"admin:fileCreateTransferToken",
		"admin:fileMkdir",
		"admin:fileDelete",
		"admin:fileMove",
		"admin:fileCopy",
		"admin:fileChmod",
		"admin:fileChown",
		"admin:fileSearch",
	)
	registerScopes(rpc.ScopeNotificationsRead,
		"admin:listNotificationChannels",
		"admin:getNotificationChannelConfiguration",
		"admin:listOfflineNotifications",
		"admin:getPushSettings",
		"admin:listPushDevices",
	)
	registerScopes(rpc.ScopeNotificationsWrite,
		"admin:editOfflineNotification",
		"admin:enableOfflineNotification",
		"admin:disableOfflineNotification",
		"admin:sendNotification",
		"admin:setPushSettings",
		"admin:registerPushDevice",
		"admin:unregisterPushDevice",
		"admin:testPush",
	)
	registerScopes(rpc.ScopeSystemRead,
		"admin:getSettings",
		"admin:getLastRunVersion",
		"admin:getOidcProvider",
		"admin:getLogs",
		"admin:getSessions",
		"admin:getDatabaseSize",
		"admin:testGeoip",
		"admin:listPlugins",
		"admin:getPluginLogs",
		"admin:getPluginConfiguration",
		"admin:listMetricDefinitions",
		"admin:getMetricMigrationStatus",
	)
	registerScopes(rpc.ScopeSystemWrite,
		// A channel's script runs on the controller and its URL is fetched from
		// it; changing or test-running channels is system-level, not notifications:write.
		"admin:setNotificationChannelConfiguration",
		"admin:testSendMessage",
		"admin:editSettings",
		"admin:setOidcProvider",
		"admin:deleteSession",
		"admin:deleteAllSessions",
		"admin:vacuumDatabase",
		"admin:setPluginEnabled",
		"admin:deletePlugin",
		"admin:setPluginConfiguration",
		"admin:updateMetricDefinition",
		"admin:startMetricMigration",
		"admin:cancelMetricMigration",
	)
	// Raw SQL inspection and execution are restricted to interactive admin user sessions.
	rpc.RegisterUserSessionOnly(
		"admin:dbTables",
		"admin:dbQuery",
		"admin:dbExec",
	)
}

func registerScopes(scope string, methods ...string) {
	for _, method := range methods {
		rpc.RegisterMethodScope(method, scope)
	}
}
