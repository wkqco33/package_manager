package cmd

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wkqco33/wcli"

	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/logger"
)

var cacheCmd = &wcli.Command{
	Use:   "cache",
	Short: "다운로드 캐시 관리",
}

var cacheListCmd = &wcli.Command{
	Use:   "list",
	Short: "캐시된 아카이브 목록 표시",
	Run: func(ctx *wcli.Context) error {
		dir, err := config.GetCacheDir()
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			logger.Info("캐시된 파일이 없습니다.")
			return nil
		}
		if err != nil {
			return err
		}
		count := 0
		for _, entry := range entries {
			if entry.IsDir() || filepath.Ext(entry.Name()) == ".tmp" {
				continue
			}
			info, statErr := entry.Info()
			if statErr != nil {
				continue
			}
			fmt.Printf("  %s (%d bytes)\n", entry.Name(), info.Size())
			count++
		}
		if count == 0 {
			logger.Info("캐시된 파일이 없습니다.")
		}
		return nil
	},
}

func newCacheCleanCommand() *wcli.Command {
	var olderThan time.Duration
	var maxSize string
	var cleanCmd *wcli.Command
	cleanCmd = &wcli.Command{
		Use:   "clean",
		Short: "다운로드 캐시 삭제",
		Long:  `전체 캐시를 삭제합니다. --older-than 또는 --max-size를 지정하면 조건에 맞는 캐시 파일만 오래된 순서로 삭제합니다.`,
		Run: func(ctx *wcli.Context) error {
			dir, err := config.GetCacheDir()
			if err != nil {
				return err
			}
			olderThanSet := cleanCmd.FlagsChanged("older-than")
			maxSizeSet := cleanCmd.FlagsChanged("max-size")
			if !olderThanSet && !maxSizeSet {
				if err := os.RemoveAll(dir); err != nil {
					return err
				}
				logger.Success("다운로드 캐시를 삭제했습니다.")
				return nil
			}
			if olderThanSet && olderThan <= 0 {
				return fmt.Errorf("--older-than 값은 0보다 커야 합니다: %s", olderThan)
			}
			limit := int64(0)
			if maxSizeSet {
				limit, err = parseByteSize(maxSize)
				if err != nil {
					return err
				}
				if limit <= 0 {
					return fmt.Errorf("--max-size 값은 0보다 커야 합니다: %s", maxSize)
				}
			}
			removed, freed, err := pruneCache(dir, time.Now(), olderThan, limit)
			if err != nil {
				return err
			}
			logger.Success("캐시 %d개 파일을 삭제했습니다 (%d bytes 확보).", removed, freed)
			return nil
		},
	}
	cleanCmd.Flags().DurationVar(&olderThan, "older-than", "", 0, "지정 기간보다 오래된 캐시 파일만 삭제 (예: 168h)")
	cleanCmd.Flags().StringVar(&maxSize, "max-size", "", "", "캐시 총 크기 상한 (예: 500MB, 1GiB) — 초과 시 오래된 파일부터 삭제")
	return cleanCmd
}

var cacheCleanCmd = newCacheCleanCommand()

// cacheEntry is one prunable file in the download cache.
type cacheEntry struct {
	path    string
	size    int64
	modTime time.Time
}

// pruneCache removes cache files older than olderThan and then the oldest files
// until the remaining total fits within maxSize. Values <= 0 disable that rule.
func pruneCache(dir string, now time.Time, olderThan time.Duration, maxSize int64) (int, int64, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	files := make([]cacheEntry, 0, len(entries))
	for _, entry := range entries {
		// Skip directories and in-progress downloads owned by a running install.
		if entry.IsDir() || strings.HasSuffix(entry.Name(), ".part") {
			continue
		}
		info, statErr := entry.Info()
		if statErr != nil {
			continue
		}
		files = append(files, cacheEntry{
			path:    filepath.Join(dir, entry.Name()),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].modTime.Equal(files[j].modTime) {
			return files[i].path < files[j].path
		}
		return files[i].modTime.Before(files[j].modTime)
	})

	removed := 0
	var freed int64
	remaining := make([]cacheEntry, 0, len(files))
	for _, file := range files {
		if olderThan > 0 && now.Sub(file.modTime) > olderThan {
			if removeErr := os.Remove(file.path); removeErr != nil {
				return removed, freed, removeErr
			}
			removed++
			freed += file.size
			continue
		}
		remaining = append(remaining, file)
	}

	if maxSize > 0 {
		var total int64
		for _, file := range remaining {
			total += file.size
		}
		for _, file := range remaining {
			if total <= maxSize {
				break
			}
			if removeErr := os.Remove(file.path); removeErr != nil {
				return removed, freed, removeErr
			}
			total -= file.size
			removed++
			freed += file.size
		}
	}
	return removed, freed, nil
}

// parseByteSize parses "500MB", "1GiB", "1024" style limits.
func parseByteSize(value string) (int64, error) {
	text := strings.ToUpper(strings.TrimSpace(value))
	if text == "" {
		return 0, fmt.Errorf("크기 값이 비어 있습니다")
	}
	units := []struct {
		suffix string
		factor int64
	}{
		{"GIB", 1 << 30},
		{"GB", 1000 * 1000 * 1000},
		{"MIB", 1 << 20},
		{"MB", 1000 * 1000},
		{"KIB", 1 << 10},
		{"KB", 1000},
		{"B", 1},
	}
	for _, unit := range units {
		if !strings.HasSuffix(text, unit.suffix) {
			continue
		}
		number := strings.TrimSpace(strings.TrimSuffix(text, unit.suffix))
		parsed, err := strconv.ParseInt(number, 10, 64)
		if err != nil || parsed < 0 {
			return 0, fmt.Errorf("크기를 해석할 수 없습니다: %s", value)
		}
		if parsed > math.MaxInt64/unit.factor {
			return 0, fmt.Errorf("크기가 너무 큽니다: %s", value)
		}
		return parsed * unit.factor, nil
	}
	parsed, err := strconv.ParseInt(text, 10, 64)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("크기를 해석할 수 없습니다(예: 500MB, 1GiB): %s", value)
	}
	return parsed, nil
}

func init() {
	cacheCmd.AddCommand(cacheListCmd)
	cacheCmd.AddCommand(cacheCleanCmd)
	rootCmd.AddCommand(cacheCmd)
}
