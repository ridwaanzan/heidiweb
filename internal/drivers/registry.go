package drivers

import (
	"fmt"
	"strings"

	"database-manager/internal/models"
)

// FactoryFunc constructs a new BaseDriver for a given DatabaseType.
type FactoryFunc func(dbType models.DatabaseType) BaseDriver

var registeredFactories = make(map[models.DatabaseType]FactoryFunc)

// RegisterDriver registers a driver constructor for a DatabaseType.
func RegisterDriver(dbType models.DatabaseType, fn FactoryFunc) {
	registeredFactories[dbType] = fn
}

// NewDriver creates a new BaseDriver instance for the given DatabaseType.
func NewDriver(dbType models.DatabaseType) (BaseDriver, error) {
	norm := models.DatabaseType(strings.ToLower(strings.TrimSpace(string(dbType))))
	if fn, ok := registeredFactories[norm]; ok {
		return fn(norm), nil
	}
	return nil, fmt.Errorf("unsupported database driver type: %s", dbType)
}
