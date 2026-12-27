package apiserver

import (
	"encoding/json"
	"net/http"

	"controller/internal/apiserver/auth"
	"controller/internal/apiserver/device"
	"controller/internal/apiserver/firmware_image"
	"controller/internal/apiserver/group"
	"controller/internal/apiserver/settings"
	"controller/internal/apiserver/stat"
	"controller/internal/apiserver/task"
	"controller/web"
)

func (s *Server) setupRoutes() {
	s.Mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(healthResponse())
	})

	authMW := AuthMiddleware(s.DataStore)

	// /a/session is the credential exchange itself (POST = login) / who-am-I
	// (GET) / logout (DELETE) - POST is deliberately outside authMW, see
	// auth.HandleSessionCreate's doc comment.
	s.Mux.HandleFunc("POST /a/session", auth.HandleSessionCreate(s.DataStore, s.Validator))
	s.Mux.HandleFunc("GET /a/session", authMW(auth.HandleSessionGet()))
	s.Mux.HandleFunc("DELETE /a/session", authMW(auth.HandleSessionDelete(s.DataStore)))
	s.Mux.HandleFunc("POST /a/token", authMW(auth.HandleTokenCreate(s.DataStore, s.Validator)))
	s.Mux.HandleFunc("GET /a/token", authMW(auth.HandleTokenList(s.DataStore)))
	s.Mux.HandleFunc("DELETE /a/token/{id}", authMW(auth.HandleTokenDelete(s.DataStore)))

	// User management - admin-only (the only user-management surface, per
	// Roadmap.md F3).
	s.Mux.HandleFunc("GET /api/users", authMW(AdminOnly(auth.HandleUserList(s.DataStore))))
	s.Mux.HandleFunc("POST /api/users", authMW(AdminOnly(auth.HandleUserCreate(s.DataStore, s.Validator))))
	s.Mux.HandleFunc("PATCH /api/users/{id}", authMW(AdminOnly(auth.HandleUserUpdate(s.DataStore, s.Validator))))
	s.Mux.HandleFunc("DELETE /api/users/{id}", authMW(AdminOnly(auth.HandleUserDelete(s.DataStore))))

	s.Mux.HandleFunc("POST /api/devices", authMW(device.HandleCreate(s.DataStore, s.Validator, s.CA, s.ClientCertDir, s.RootCACertPEM)))
	s.Mux.HandleFunc("GET /api/devices", authMW(device.HandleList(s.DataStore)))
	s.Mux.HandleFunc("GET /api/devices/{id}", authMW(device.HandleGet(s.DataStore)))
	s.Mux.HandleFunc("GET /api/devices/{id}/packages", authMW(device.HandleListPackages(s.DataStore)))
	s.Mux.HandleFunc("PUT /api/devices/{id}/comment", authMW(device.HandleSetComment(s.DataStore)))
	s.Mux.HandleFunc("PUT /api/devices/{id}/name", authMW(device.HandleSetName(s.DataStore)))
	s.Mux.HandleFunc("PUT /api/devices/{id}/group", authMW(device.HandleSetGroup(s.DataStore)))
	s.Mux.HandleFunc("DELETE /api/devices/{id}", authMW(device.HandleDelete(s.DataStore)))

	s.Mux.HandleFunc("GET /api/firmware", authMW(handleFirmwareInfo))
	s.Mux.HandleFunc("GET /api/firmware-models", authMW(handleFirmwareModels(s.DataStore)))
	s.Mux.HandleFunc("GET /api/agent", authMW(handleAgentInfo))

	s.Mux.HandleFunc("GET /api/firmware-images", authMW(firmware_image.HandleList(s.DataStore)))
	s.Mux.HandleFunc("GET /api/firmware-images/available/{model}", authMW(firmware_image.HandleAvailable(s.DataStore)))
	s.Mux.HandleFunc("POST /api/firmware-images/fetch", authMW(firmware_image.HandleFetch(s.DataStore, s.Validator)))
	s.Mux.HandleFunc("POST /api/firmware-images/upload", authMW(firmware_image.HandleUpload(s.DataStore)))
	s.Mux.HandleFunc("DELETE /api/firmware-images/{id}", authMW(firmware_image.HandleDelete(s.DataStore)))

	s.Mux.HandleFunc("POST /api/devices/{id}/tasks", authMW(task.HandleCreateGeneric(s.DataStore, s.Validator, s.Publisher)))
	s.Mux.HandleFunc("GET /api/devices/{id}/tasks", authMW(task.HandleListByDevice(s.DataStore)))
	s.Mux.HandleFunc("POST /api/devices/{id}/config", authMW(task.HandleCreateConfig(s.DataStore, s.Validator, s.Publisher)))
	s.Mux.HandleFunc("POST /api/devices/{id}/reboot", authMW(task.HandleCreateReboot(s.DataStore, s.Publisher)))
	s.Mux.HandleFunc("POST /api/devices/{id}/package_upgrade", authMW(task.HandleCreatePackageUpgrade(s.DataStore, s.Validator, s.Publisher)))
	s.Mux.HandleFunc("POST /api/devices/{id}/apply_config", authMW(task.HandleApplyConfig(s.DataStore, s.Publisher)))
	s.Mux.HandleFunc("POST /api/devices/{id}/upgrade", authMW(task.HandleUpgrade(s.DataStore, s.Validator, s.Publisher)))
	s.Mux.HandleFunc("GET /api/tasks/{task_id}", authMW(task.HandleGet(s.DataStore)))

	s.Mux.HandleFunc("GET /api/stats_group/{id}/aggregate/{task}", authMW(stat.HandleGetAggregate(s.DataStore)))
	s.Mux.HandleFunc("GET /api/stats_group/{id}/timeseries/{task}", authMW(stat.HandleGetTimeseries(s.DataStore)))
	s.Mux.HandleFunc("GET /api/stats_group/{id}/dashboard", authMW(stat.HandleGetDashboard(s.DataStore)))
	s.Mux.HandleFunc("GET /api/stats_group/{id}/devices", authMW(stat.HandleGetGroupDevices(s.DataStore)))

	s.Mux.HandleFunc("GET /api/stats_device/{id}/last/{task}", authMW(stat.HandleGetLast(s.DataStore)))
	s.Mux.HandleFunc("GET /api/stats_device/{id}/timeseries/{task}", authMW(stat.HandleGetDeviceTimeseries(s.DataStore)))
	s.Mux.HandleFunc("GET /api/stats_device/{id}/timeseries/online", authMW(stat.HandleGetOnlineHistory(s.DataStore)))
	s.Mux.HandleFunc("GET /api/stats_device/{id}/sawtooth/{metric}", authMW(stat.HandleGetSawtooth(s.DataStore)))
	s.Mux.HandleFunc("GET /api/stats_device/{id}/wifi_ssid", authMW(stat.HandleGetDeviceWifiSSID(s.DataStore)))
	s.Mux.HandleFunc("GET /api/stats_group/{id}/wifi_ssid", authMW(stat.HandleGetGroupWifiSSID(s.DataStore)))

	s.Mux.HandleFunc("POST /api/groups", authMW(group.HandleCreate(s.DataStore, s.Validator)))
	s.Mux.HandleFunc("GET /api/groups", authMW(group.HandleList(s.DataStore)))
	s.Mux.HandleFunc("GET /api/groups/{id}", authMW(group.HandleGet(s.DataStore)))
	s.Mux.HandleFunc("PATCH /api/groups/{id}", authMW(group.HandleUpdate(s.DataStore, s.Validator)))
	s.Mux.HandleFunc("DELETE /api/groups/{id}", authMW(group.HandleDelete(s.DataStore)))

	s.Mux.HandleFunc("GET /api/groups/{id}/settings/general", authMW(settings.HandleGeneralGet(s.DataStore)))
	s.Mux.HandleFunc("PUT /api/groups/{id}/settings/general", authMW(settings.HandleGeneralPut(s.DataStore, s.Validator)))
	s.Mux.HandleFunc("DELETE /api/groups/{id}/settings/general", authMW(settings.HandleGeneralDelete(s.DataStore)))

	s.Mux.HandleFunc("GET /api/groups/{id}/settings/device_network", authMW(settings.HandleDeviceNetworkGet(s.DataStore)))
	s.Mux.HandleFunc("PUT /api/groups/{id}/settings/device_network", authMW(settings.HandleDeviceNetworkPut(s.DataStore, s.Validator)))
	s.Mux.HandleFunc("DELETE /api/groups/{id}/settings/device_network", authMW(settings.HandleDeviceNetworkDelete(s.DataStore)))

	s.Mux.HandleFunc("GET /api/devices/{id}/settings/network_static_ips", authMW(settings.HandleDeviceStaticIPsGet(s.DataStore)))
	s.Mux.HandleFunc("PUT /api/devices/{id}/settings/network_static_ips", authMW(settings.HandleDeviceStaticIPsPut(s.DataStore)))

	s.Mux.HandleFunc("GET /api/devices/{id}/settings/network_macs", authMW(settings.HandleDeviceNetworkMACsGet(s.DataStore)))
	s.Mux.HandleFunc("PUT /api/devices/{id}/settings/network_macs", authMW(settings.HandleDeviceNetworkMACsPut(s.DataStore)))

	s.Mux.HandleFunc("GET /api/groups/{id}/settings/device_system", authMW(settings.HandleDeviceSystemGet(s.DataStore)))
	s.Mux.HandleFunc("PUT /api/groups/{id}/settings/device_system", authMW(settings.HandleDeviceSystemPut(s.DataStore, s.Validator)))
	s.Mux.HandleFunc("DELETE /api/groups/{id}/settings/device_system", authMW(settings.HandleDeviceSystemDelete(s.DataStore)))

	s.Mux.HandleFunc("GET /api/groups/{id}/settings/device_ssh", authMW(settings.HandleDeviceSSHGet(s.DataStore)))
	s.Mux.HandleFunc("PUT /api/groups/{id}/settings/device_ssh", authMW(settings.HandleDeviceSSHPut(s.DataStore, s.Validator)))
	s.Mux.HandleFunc("DELETE /api/groups/{id}/settings/device_ssh", authMW(settings.HandleDeviceSSHDelete(s.DataStore)))

	s.Mux.HandleFunc("GET /api/groups/{id}/settings/device_wireless", authMW(settings.HandleDeviceWirelessGet(s.DataStore)))
	s.Mux.HandleFunc("PUT /api/groups/{id}/settings/device_wireless", authMW(settings.HandleDeviceWirelessPut(s.DataStore, s.Validator)))
	s.Mux.HandleFunc("DELETE /api/groups/{id}/settings/device_wireless", authMW(settings.HandleDeviceWirelessDelete(s.DataStore)))

	s.Mux.HandleFunc("GET /api/settings/global_system", authMW(settings.HandleGlobalSystemGet(s.DataStore)))
	s.Mux.HandleFunc("PUT /api/settings/global_system", authMW(AdminOnly(settings.HandleGlobalSystemPut(s.DataStore, s.Validator))))
	s.Mux.HandleFunc("DELETE /api/settings/global_system", authMW(AdminOnly(settings.HandleGlobalSystemDelete(s.DataStore))))

	s.Mux.HandleFunc("GET /api/settings/{kind}/{target}/{id}", authMW(settings.HandleGetResolved(s.DataStore)))

	// The embedded WebUI (server/frontend/, see the web package's doc comment)
	// - mounted last/at the least specific pattern. Go's http.ServeMux always
	// prefers the more specific pattern regardless of registration order, so
	// this never shadows a real /api/*, /a/*, or /healthz route above. Every
	// route but /login is gated: an unauthenticated page load is redirected to
	// /login server-side, rather than relying solely on the SPA's client-side
	// redirect.
	s.Mux.Handle("/", web.NewHandler(func(r *http.Request) bool {
		return IsAuthenticatedRequest(r, s.DataStore)
	}))
}
