package cli

import (
	"github.com/KeveenMenezes/baton/internal/assets"
	"github.com/KeveenMenezes/baton/internal/config"
)

// The roles and templates baton ships (internal/assets) under the user's overrides in the config folder
// (~/.config/baton/{roles,templates}/: <name> replaces, <name>.local.md is appended).

// assetSet is the embedded assets under the config folder's overrides.
func assetSet() assets.Set { return assets.Set{Dir: config.Dir(host.Getenv)} }

// screenEnv is the screen's settings with the roles folder the agents read: TASK_ROLES_DIR when set (the bash task
// and the tests set it), else the embedded roles with their overrides, written out to the state folder.
func (e *env) screenEnv() config.Screen {
	sc := e.Screen
	if sc.RolesDir != "" {
		return sc
	}
	d, err := assetSet().Materialize(assets.StateDir(host.Getenv))
	if err != nil {
		e.warn("the roles: " + err.Error())
	}
	sc.RolesDir = d
	return sc
}
