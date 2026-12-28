package config

import "golang.org/x/sys/windows"

// adminOwns looks at the owner only: what somebody else puts into a folder
// under ProgramData is theirs.
func adminOwns(path string) bool {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return false
	}
	switch owner.String() {
	case "S-1-5-18", "S-1-5-32-544", // SYSTEM, Administrators
		"S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464": // TrustedInstaller
		return true
	}
	return false
}
