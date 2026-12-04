package common

import "os"

// Preserve native behavior when unset; an invalid explicit value fails closed.
func PasswordRecoveryEnabled() bool {
	return os.Getenv("ACCOUNT_PASSWORD_RECOVERY_ENABLED") == "" || GetEnvOrDefaultBool("ACCOUNT_PASSWORD_RECOVERY_ENABLED", false)
}

func EmailBindingEnabled() bool {
	return os.Getenv("ACCOUNT_EMAIL_BINDING_ENABLED") == "" || GetEnvOrDefaultBool("ACCOUNT_EMAIL_BINDING_ENABLED", false)
}
