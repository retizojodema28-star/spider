package site

import (
	"math"
	"syscall"

	"github.com/gin-gonic/gin"
)

const (
	diskWarnUsedPct     = 70.0
	diskCriticalUsedPct = 85.0
)

// DiskUsageStat 记录指定挂载分区的实时容量与 Inode（文件索引号）水位指标。
type DiskUsageStat struct {
	Path          string  `json:"path"`
	TotalBytes    uint64  `json:"total_bytes"`
	FreeBytes     uint64  `json:"free_bytes"`
	UsedBytes     uint64  `json:"used_bytes"`
	TotalGB       float64 `json:"total_gb"`
	FreeGB        float64 `json:"free_gb"`
	UsedPct       float64 `json:"used_pct"`
	InodesTotal   uint64  `json:"inodes_total"`
	InodesFree    uint64  `json:"inodes_free"`
	InodesUsedPct float64 `json:"inodes_used_pct"`
	Status        string  `json:"status"` // healthy | warning | critical
}

func roundTwoDecimals(v float64) float64 {
	return math.Round(v*100) / 100
}

// ReadDiskUsageStat 使用底层 statfs 系统调用零阻塞读取磁盘空间与 Inode 使用率（耗时 < 5 微秒）。
func ReadDiskUsageStat(path string) (DiskUsageStat, bool) {
	if path == "" {
		path = "/"
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil || st.Blocks == 0 {
		return DiskUsageStat{Path: path, Status: "unknown"}, false
	}
	bsize := uint64(st.Bsize)
	total := st.Blocks * bsize
	free := st.Bavail * bsize
	if free > total {
		free = total
	}
	used := total - free
	usedPct := 0.0
	if total > 0 {
		usedPct = float64(used) * 100.0 / float64(total)
	}
	inodesUsedPct := 0.0
	if st.Files > 0 && st.Ffree <= st.Files {
		inodesUsedPct = float64(st.Files-st.Ffree) * 100.0 / float64(st.Files)
	}
	status := "healthy"
	if usedPct >= diskCriticalUsedPct || inodesUsedPct >= 80.0 {
		status = "critical"
	} else if usedPct >= diskWarnUsedPct || inodesUsedPct >= 65.0 {
		status = "warning"
	}
	const gb = float64(1024 * 1024 * 1024)
	return DiskUsageStat{
		Path:          path,
		TotalBytes:    total,
		FreeBytes:     free,
		UsedBytes:     used,
		TotalGB:       roundTwoDecimals(float64(total) / gb),
		FreeGB:        roundTwoDecimals(float64(free) / gb),
		UsedPct:       roundTwoDecimals(usedPct),
		InodesTotal:   st.Files,
		InodesFree:    st.Ffree,
		InodesUsedPct: roundTwoDecimals(inodesUsedPct),
		Status:        status,
	}, true
}

func collectRuntimeDiskHealth() gin.H {
	rootStat, _ := ReadDiskUsageStat("/")
	tmpStat, _ := ReadDiskUsageStat("/tmp")
	overall := rootStat.Status
	if tmpStat.Status == "critical" || rootStat.Status == "critical" {
		overall = "critical"
	} else if tmpStat.Status == "warning" && overall == "healthy" {
		overall = "warning"
	}
	return gin.H{
		"overall_status": overall,
		"warn_pct":       diskWarnUsedPct,
		"critical_pct":   diskCriticalUsedPct,
		"root":           rootStat,
		"tmp":            tmpStat,
	}
}
