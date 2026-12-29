//go:build !linux

package control

func collectStatusPlatform(host *statusHost) {
	host.UptimeSeconds = statusUnavailable[float64]()
	host.LoadAverage = statusUnavailable[[3]float64]()
	host.Memory = statusUnavailable[statusMemory]()
	host.RootFilesystem = statusUnavailable[statusFilesystem]()
}
