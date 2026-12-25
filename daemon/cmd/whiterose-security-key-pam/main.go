// This static, fixed-path helper is called by pam_exec. It can only allow a
// FIDO2 challenge to run, not satisfy PAM by itself. Failure skips that
// challenge and retains the packaged password path.
package main

import (
	"os"

	"whiterose/daemon/internal/securitykeys"
)

func main() {
	if len(os.Args) != 2 || os.Geteuid() != 0 || os.Getenv("PAM_TYPE") != "auth" ||
		os.Getenv("PAM_RHOST") != "" ||
		!securitykeys.SystemPAM().PermitKey(os.Args[1], os.Getenv("PAM_USER"), os.Getenv("PAM_SERVICE")) {
		os.Exit(1)
	}
}
