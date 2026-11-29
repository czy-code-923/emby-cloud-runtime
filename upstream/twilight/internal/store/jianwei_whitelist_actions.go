package store

func ValidWhitelistAction(r RegCode) bool {
	return r.WhitelistAction == "" || r.ServiceID == "" && r.Type == 3 && (r.WhitelistAction == "register" || r.WhitelistAction == "renew") && (r.Days == -1 || r.Days > 0 && r.Days <= 3650)
}
