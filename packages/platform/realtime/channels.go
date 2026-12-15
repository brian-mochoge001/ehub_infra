// Package realtime defines the Redis Pub/Sub channel names shared by dispatch
// and the gateway. Keeping the names in one package prevents a publisher and a
// subscriber from silently drifting onto different channels.
package realtime

import "strings"

// DriverChannel carries offers and job-state changes for one driver.
func DriverChannel(driverID string) string {
	return "dispatch:events:driver:" + strings.TrimSpace(driverID)
}

// DriverLocationChannel carries only a driver's live position. It is separate
// from DriverChannel so a rider tracking a trip cannot receive the driver's
// offers for other customers.
func DriverLocationChannel(driverID string) string {
	return DriverChannel(driverID) + ":location"
}
