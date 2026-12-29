package control

func userFileScopes(snapshot, issuer []string) []string {
	out := []string{"hosting.read"}
	// Key-backed tenant sessions retain both the issuance snapshot and live
	// issuer ceiling. Adding a tenant capability to a key cannot upgrade an
	// existing session or login token that never received it.
	for _, scope := range []string{"hosting.files.read", "hosting.files.write", "hosting.runtime", "hosting.databases", "hosting.database_users"} {
		for _, original := range snapshot {
			if original == scope && hasScope(issuer, scope) {
				out = append(out, scope)
				break
			}
		}
	}
	return out
}
func issueUserScopes(issuer []string) []string {
	return userFileScopes(passwordUserScopes(), issuer)
}

func passwordUserScopes() []string {
	return []string{"hosting.read", "hosting.files.read", "hosting.files.write", "hosting.runtime", "hosting.databases", "hosting.database_users"}
}
