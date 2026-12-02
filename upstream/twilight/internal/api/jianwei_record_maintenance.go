package api

import "net/http"

func (a *App) handleMaintenanceRecords(w http.ResponseWriter, r *http.Request, p Params) {
	kind := p["kind"]
	if r.Method == http.MethodGet {
		items, err := a.store().MaintenanceRecords(kind)
		if statusFromError(w, err) {
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		ok(w, "OK", map[string]any{"items": items})
		return
	}
	body := decodeMap(r)
	if requireAdmin(w, r) || !requireWebUIIntent(w, r, "record-delete") || !a.twoFactorPassword(w, r, body) {
		return
	}
	if statusFromError(w, a.store().DeleteMaintenanceRecord(kind, p["id"], stringValue(body, "revision"))) {
		return
	}
	a.audit(r, "maintenance_record_deleted", "system", current(r).User.UID, map[string]any{"kind": kind, "id": p["id"]})
	ok(w, "记录已删除，不影响任务计划、业务配置和账务", nil)
}
