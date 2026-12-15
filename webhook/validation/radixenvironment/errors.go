package radixenvironment

import (
	"errors"
)

var (
	ErrInternalError                 = errors.New("internal error. Please try again later or contact support if the issue persists")
	ErrNameMismatch                  = errors.New("metadata.name must be '<spec.appName>-<spec.envName>'")
	ErrAppLabelMismatch              = errors.New("label radix-app must equal spec.appName")
	ErrApplicationNotFound           = errors.New("application does not exist")
	ErrEnvironmentNameIsNotAvailable = errors.New("environment name is not available. it is already in use or conflicts with reserved namespace")
	ErrEnvironmentNameReserved       = errors.New("environment name is not available. the combined application and environment name is reserved for another application")
	ErrAppNameImmutable              = errors.New("spec.appName is immutable")
	ErrEnvNameImmutable              = errors.New("spec.envName is immutable")
)
