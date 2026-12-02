package api

import (
	"net/http"
	"net/url"
)

func (a *App) handleSettingsIndex(w http.ResponseWriter, r *http.Request, _ Params) {
	items := []map[string]string{}
	for _, m := range controlModules() {
		items = append(items, map[string]string{"id": "module:" + m.ID, "label": m.Name, "description": m.Description, "url": m.URL, "section": "模块"})
	}
	for _, s := range configSectionDefs() {
		for _, f := range s.Fields {
			items = append(items, map[string]string{"id": s.Key + "." + f.Key, "label": f.Label, "description": f.Description, "section": s.Title, "url": "/admin/config?find=" + url.QueryEscape(f.Key) + "#section-" + url.PathEscape(s.Key)})
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	ok(w, "OK", map[string]any{"items": items, "registration": a.memberRegistration()})
}
