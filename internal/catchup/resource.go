package catchup

import (
	"os"
	"runtime"
)

// ResourceUsage is what the Configurações screen shows next to the
// retention setting, so the user has some idea of what the app is
// actually costing them locally.
type ResourceUsage struct {
	DBSizeBytes int64  `json:"dbSizeBytes"`
	MemoryBytes uint64 `json:"memoryBytes"`
}

// GetResourceUsage reports catchup.db's file size and this process's
// current memory usage. It's Go's own heap (runtime.MemStats.Alloc), not
// the OS's RSS — good enough to give a sense of scale without pulling in a
// separate dependency (e.g. gopsutil) just for this on a personal desktop
// app.
func GetResourceUsage(dbPath string) ResourceUsage {
	var usage ResourceUsage
	if info, err := os.Stat(dbPath); err == nil {
		usage.DBSizeBytes = info.Size()
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	usage.MemoryBytes = mem.Alloc
	return usage
}
