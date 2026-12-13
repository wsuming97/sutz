package utils

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/protocol/v1"
)

func topKAvgFloat32Desc(vals []float32, k int) float32 {
	slices.Sort(vals)
	var sum float32
	n := len(vals)
	for i := n - 1; i >= n-k; i-- {
		sum += vals[i]
	}
	return sum / float32(k)
}

func topKAvgInt64Desc(vals []int64, k int) int64 {
	slices.Sort(vals)
	var sum int64
	n := len(vals)
	for i := n - 1; i >= n-k; i-- {
		sum += vals[i]
	}
	return sum / int64(k)
}

// AverageReport 根据 topPercentage 参数计算报告的平均值（不修改调用方切片）。
// 如果 topPercentage 为 0，则计算所有记录的平均值。
// 如果 topPercentage 大于 0 且小于等于 1，则计算从大到小排序后的前 topPercentage 记录的平均值。
func AverageReport(uuid string, t time.Time, records []v1.Report, topPercentage float64) models.Record {
	count := len(records)
	if count == 0 {
		return models.Record{}
	}

	latestIndex := latestReportIndex(records)
	latest := &records[latestIndex]

	if !(topPercentage > 0 && topPercentage <= 1) {
		var sumCPU, sumLOAD, sumGPU float32
		var sumRAM, sumSWAP, sumDISK, sumNETIn, sumNETOut int64
		var sumPROCESS, sumConnections, sumConnectionsUDP int
		for i := range records {
			r := &records[i]
			sumCPU += float32(r.CPU.Usage)
			sumLOAD += float32(r.Load.Load1)
			if r.GPU != nil {
				sumGPU += float32(r.GPU.AverageUsage)
			}
			sumRAM += r.Ram.Used
			sumSWAP += r.Swap.Used
			sumDISK += r.Disk.Used
			sumNETIn += r.Network.Down
			sumNETOut += r.Network.Up
			sumPROCESS += r.Process
			sumConnections += r.Connections.TCP
			sumConnectionsUDP += r.Connections.UDP
		}
		return models.Record{
			Client:         uuid,
			Time:           models.FromTime(t),
			Cpu:            sumCPU / float32(count),
			Gpu:            sumGPU / float32(count),
			Ram:            sumRAM / int64(count),
			RamTotal:       latest.Ram.Total,
			Swap:           sumSWAP / int64(count),
			SwapTotal:      latest.Swap.Total,
			Load:           sumLOAD / float32(count),
			Temp:           0,
			Disk:           sumDISK / int64(count),
			DiskTotal:      latest.Disk.Total,
			NetIn:          sumNETIn / int64(count),
			NetOut:         sumNETOut / int64(count),
			NetTotalUp:     latest.Network.TotalUp,
			NetTotalDown:   latest.Network.TotalDown,
			Process:        sumPROCESS / count,
			Connections:    sumConnections / count,
			ConnectionsUdp: sumConnectionsUDP / count,
		}
	}

	k := int(float64(count) * topPercentage)
	if k == 0 {
		k = 1
	}

	var cpuBuf, loadBuf, gpuBuf [64]float32
	var ramBuf, swapBuf, diskBuf, netInBuf, netOutBuf, procBuf, tcpBuf, udpBuf [64]int64
	var cpu, load, gpu []float32
	var ram, swap, disk, netIn, netOut, proc, tcp, udp []int64

	if count <= 64 {
		cpu = cpuBuf[:count]
		load = loadBuf[:count]
		gpu = gpuBuf[:count]
		ram = ramBuf[:count]
		swap = swapBuf[:count]
		disk = diskBuf[:count]
		netIn = netInBuf[:count]
		netOut = netOutBuf[:count]
		proc = procBuf[:count]
		tcp = tcpBuf[:count]
		udp = udpBuf[:count]
	} else {
		fSlab := make([]float32, count*3)
		cpu = fSlab[0:count]
		load = fSlab[count : count*2]
		gpu = fSlab[count*2 : count*3]

		iSlab := make([]int64, count*8)
		ram = iSlab[0:count]
		swap = iSlab[count : count*2]
		disk = iSlab[count*2 : count*3]
		netIn = iSlab[count*3 : count*4]
		netOut = iSlab[count*4 : count*5]
		proc = iSlab[count*5 : count*6]
		tcp = iSlab[count*6 : count*7]
		udp = iSlab[count*7 : count*8]
	}

	for i := range records {
		r := &records[i]
		cpu[i] = float32(r.CPU.Usage)
		load[i] = float32(r.Load.Load1)
		if r.GPU != nil {
			gpu[i] = float32(r.GPU.AverageUsage)
		} else {
			gpu[i] = 0
		}
		ram[i] = r.Ram.Used
		swap[i] = r.Swap.Used
		disk[i] = r.Disk.Used
		netIn[i] = r.Network.Down
		netOut[i] = r.Network.Up
		proc[i] = int64(r.Process)
		tcp[i] = int64(r.Connections.TCP)
		udp[i] = int64(r.Connections.UDP)
	}

	return models.Record{
		Client:         uuid,
		Time:           models.FromTime(t),
		Cpu:            topKAvgFloat32Desc(cpu, k),
		Gpu:            topKAvgFloat32Desc(gpu, k),
		Ram:            topKAvgInt64Desc(ram, k),
		RamTotal:       latest.Ram.Total,
		Swap:           topKAvgInt64Desc(swap, k),
		SwapTotal:      latest.Swap.Total,
		Load:           topKAvgFloat32Desc(load, k),
		Temp:           0,
		Disk:           topKAvgInt64Desc(disk, k),
		DiskTotal:      latest.Disk.Total,
		NetIn:          topKAvgInt64Desc(netIn, k),
		NetOut:         topKAvgInt64Desc(netOut, k),
		NetTotalUp:     latest.Network.TotalUp,
		NetTotalDown:   latest.Network.TotalDown,
		Process:        int(topKAvgInt64Desc(proc, k)),
		Connections:    int(topKAvgInt64Desc(tcp, k)),
		ConnectionsUdp: int(topKAvgInt64Desc(udp, k)),
	}
}

func latestReportIndex(records []v1.Report) int {
	latestIndex := 0
	for i := 1; i < len(records); i++ {
		if records[i].UpdatedAt.After(records[latestIndex].UpdatedAt) ||
			records[i].UpdatedAt.Equal(records[latestIndex].UpdatedAt) {
			latestIndex = i
		}
	}
	return latestIndex
}

func latestNetworkTotals(records []v1.Report) (int64, int64) {
	if len(records) == 0 {
		return 0, 0
	}
	idx := latestReportIndex(records)
	return records[idx].Network.TotalUp, records[idx].Network.TotalDown
}

func ComputeTrafficDelta(current, previous int64) int64 {
	if current < 0 || previous < 0 {
		return 0
	}
	if current >= previous {
		return current - previous
	}
	return current
}

// AverageGPUReports 使用与 AverageReport 相同的聚合逻辑处理GPU数据
// 返回每个GPU设备的聚合记录
func AverageGPUReports(uuid string, time time.Time, reports []v1.Report, topPercentage float64) []models.GPURecord {
	if len(reports) == 0 {
		return []models.GPURecord{}
	}

	// 收集所有GPU设备数据
	deviceData := make(map[int]struct {
		DeviceName  string
		MemTotal    []int64
		MemUsed     []int64
		Utilization []float64
		Temperature []int
	})

	for _, report := range reports {
		if report.GPU != nil && len(report.GPU.DetailedInfo) > 0 {
			for idx, gpu := range report.GPU.DetailedInfo {
				if _, exists := deviceData[idx]; !exists {
					deviceData[idx] = struct {
						DeviceName  string
						MemTotal    []int64
						MemUsed     []int64
						Utilization []float64
						Temperature []int
					}{DeviceName: gpu.Name}
				}
				data := deviceData[idx]
				data.MemTotal = append(data.MemTotal, gpu.MemoryTotal)
				data.MemUsed = append(data.MemUsed, gpu.MemoryUsed)
				data.Utilization = append(data.Utilization, gpu.Utilization)
				data.Temperature = append(data.Temperature, gpu.Temperature)
				deviceData[idx] = data
			}
		}
	}

	// 复用现有的聚合逻辑
	sumAndSort := func(values []float64, topPerc float64) float64 {
		if len(values) == 0 {
			return 0
		}
		count := len(values)
		recordsToAverageCount := count
		if topPerc > 0 && topPerc <= 1 {
			recordsToAverageCount = int(float64(count) * topPerc)
			if recordsToAverageCount == 0 && count > 0 {
				recordsToAverageCount = 1
			}
		}

		if topPerc > 0 && topPerc <= 1 {
			sort.Float64s(values)
			// 取最高的值
			var sum float64
			for i := count - recordsToAverageCount; i < count; i++ {
				sum += values[i]
			}
			return sum / float64(recordsToAverageCount)
		} else {
			var sum float64
			for _, val := range values {
				sum += val
			}
			return sum / float64(count)
		}
	}

	sumAndSortInt64 := func(values []int64, topPerc float64) int64 {
		if len(values) == 0 {
			return 0
		}
		count := len(values)
		recordsToAverageCount := count
		if topPerc > 0 && topPerc <= 1 {
			recordsToAverageCount = int(float64(count) * topPerc)
			if recordsToAverageCount == 0 && count > 0 {
				recordsToAverageCount = 1
			}
		}

		if topPerc > 0 && topPerc <= 1 {
			sort.Slice(values, func(i, j int) bool { return values[i] > values[j] })
			var sum int64
			for i := 0; i < recordsToAverageCount; i++ {
				sum += values[i]
			}
			return sum / int64(recordsToAverageCount)
		} else {
			var sum int64
			for _, val := range values {
				sum += val
			}
			return sum / int64(count)
		}
	}

	sumAndSortInt := func(values []int, topPerc float64) int {
		if len(values) == 0 {
			return 0
		}
		int64Values := make([]int64, len(values))
		for i, v := range values {
			int64Values[i] = int64(v)
		}
		return int(sumAndSortInt64(int64Values, topPerc))
	}

	// 生成每个设备的聚合记录
	var result []models.GPURecord
	for deviceIndex, data := range deviceData {
		if len(data.MemTotal) > 0 {
			record := models.GPURecord{
				Client:      uuid,
				Time:        models.FromTime(time),
				DeviceIndex: deviceIndex,
				DeviceName:  data.DeviceName,
				MemTotal:    sumAndSortInt64(data.MemTotal, topPercentage),
				MemUsed:     sumAndSortInt64(data.MemUsed, topPercentage),
				Utilization: float32(sumAndSort(data.Utilization, topPercentage)),
				Temperature: sumAndSortInt(data.Temperature, topPercentage),
			}
			result = append(result, record)
		}
	}

	return result
}

// DataMasking masks occurrences of private terms with Levenshtein similarity >= 0.8.
// Uses an exact multiset-overlap lower bound (levenshtein(a,b) >= wl - overlap) and
// pre-allocated rune DP buffers so fuzzy matching semantics are 100% preserved.
func DataMasking(str string, private []string) string {
	if str == "" || len(private) == 0 {
		return str
	}
	const mask = "********"
	const threshold = 0.8

	runes := []rune(str)
	n := len(runes)
	toMask := make([]bool, n)

	uniq := make(map[string]struct{}, len(private))
	words := make([]string, 0, len(private))
	for _, w := range private {
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		if _, ok := uniq[w]; ok {
			continue
		}
		uniq[w] = struct{}{}
		words = append(words, w)
	}
	if len(words) == 0 {
		return str
	}

	var prev, curr []int

	for _, w := range words {
		wRunes := []rune(w)
		wl := len(wRunes)
		if wl == 0 || wl > n {
			continue
		}

		// Exact maxDist matching IEEE-754: 1 - float64(dist)/float64(wl) >= threshold
		maxDist := 0
		for d := 0; d <= wl; d++ {
			if 1-float64(d)/float64(wl) >= threshold {
				maxDist = d
			} else {
				break
			}
		}
		minOverlap := wl - maxDist

		if cap(prev) < wl+1 {
			prev = make([]int, wl+1)
			curr = make([]int, wl+1)
		} else {
			prev = prev[:wl+1]
			curr = curr[:wl+1]
		}

		asciiOnly := true
		for _, r := range wRunes {
			if r < 0 || r >= 128 {
				asciiOnly = false
				break
			}
		}

		if asciiOnly {
			var patCnt [128]int
			var winCnt [128]int
			for _, r := range wRunes {
				patCnt[r]++
			}
			overlap := 0
			for j := 0; j < wl; j++ {
				r := runes[j]
				if r >= 0 && r < 128 {
					if winCnt[r] < patCnt[r] {
						overlap++
					}
					winCnt[r]++
				}
			}
			for i := 0; i <= n-wl; i++ {
				if i > 0 {
					outR := runes[i-1]
					if outR >= 0 && outR < 128 {
						if winCnt[outR] <= patCnt[outR] {
							overlap--
						}
						winCnt[outR]--
					}
					inR := runes[i+wl-1]
					if inR >= 0 && inR < 128 {
						if winCnt[inR] < patCnt[inR] {
							overlap++
						}
						winCnt[inR]++
					}
				}
				if overlap < minOverlap || allMasked(toMask[i:i+wl]) {
					continue
				}
				if levenshteinReuse(runes[i:i+wl], wRunes, prev, curr) <= maxDist {
					for k := 0; k < wl; k++ {
						toMask[i+k] = true
					}
				}
			}
		} else {
			patCnt := make(map[rune]int, wl)
			winCnt := make(map[rune]int, wl)
			for _, r := range wRunes {
				patCnt[r]++
			}
			overlap := 0
			for j := 0; j < wl; j++ {
				r := runes[j]
				if pc := patCnt[r]; pc > 0 {
					if winCnt[r] < pc {
						overlap++
					}
					winCnt[r]++
				}
			}
			for i := 0; i <= n-wl; i++ {
				if i > 0 {
					outR := runes[i-1]
					if pc := patCnt[outR]; pc > 0 {
						if winCnt[outR] <= pc {
							overlap--
						}
						winCnt[outR]--
					}
					inR := runes[i+wl-1]
					if pc := patCnt[inR]; pc > 0 {
						if winCnt[inR] < pc {
							overlap++
						}
						winCnt[inR]++
					}
				}
				if overlap < minOverlap || allMasked(toMask[i:i+wl]) {
					continue
				}
				if levenshteinReuse(runes[i:i+wl], wRunes, prev, curr) <= maxDist {
					for k := 0; k < wl; k++ {
						toMask[i+k] = true
					}
				}
			}
		}
	}

	var b strings.Builder
	b.Grow(len(str))
	i := 0
	for i < n {
		if toMask[i] {
			start := i
			for i < n && toMask[i] {
				i++
			}
			end := i
			if end-start > 5 {
				b.WriteRune(runes[start])
				b.WriteString(mask)
				b.WriteRune(runes[end-1])
			} else {
				b.WriteString(mask)
			}
		} else {
			b.WriteRune(runes[i])
			i++
		}
	}
	return b.String()
}

func allMasked(bools []bool) bool {
	for _, v := range bools {
		if !v {
			return false
		}
	}
	return true
}

func levenshteinReuse(a, b []rune, prev, curr []int) int {
	la, lb := len(a), len(b)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		ai := a[i-1]
		for j := 1; j <= lb; j++ {
			cost := 1
			if ai == b[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if ins := curr[j-1] + 1; ins < m {
				m = ins
			}
			if sub := prev[j-1] + cost; sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}
