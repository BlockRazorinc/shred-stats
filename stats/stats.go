package stats

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"blockrazor.co/wutb/shred-stats/logger"
	"blockrazor.co/wutb/shred-stats/metrics"
	"blockrazor.co/wutb/shred-stats/solana"
	"github.com/sirupsen/logrus"
)

type ShredsBySrcRecorder struct {
	mp  map[string]int // Port: num_received_shreds(default), Addr: num_received_shreds(advanced)
	mx  sync.Mutex
	log *logrus.Logger
}

func NewShredsBySrcRecorder(lg *logrus.Logger) *ShredsBySrcRecorder {
	rec := &ShredsBySrcRecorder{
		mp:  make(map[string]int),
		mx:  sync.Mutex{},
		log: lg,
	}
	return rec
}

func (r *ShredsBySrcRecorder) AddShred(src string) {
	r.mx.Lock()
	if v, ok := r.mp[src]; ok {
		r.mp[src] = v + 1
	} else {
		r.mp[src] = 1
	}
	r.mx.Unlock()
}

func (r *ShredsBySrcRecorder) TotalShredsStatics(targetSrcIps []string, baseIps map[string][]string) {
	go func() {
		targetSet := make(map[string]struct{})
		for _, ip := range targetSrcIps {
			targetSet[ip] = struct{}{}
		}

		for {
			time.Sleep(1 * time.Minute)
			r.mx.Lock()
			var totalShreds, targetShreds int64
			var baseShreds = make(map[string]int64)
			for ip, count := range r.mp {
				totalShreds += int64(count)
				if _, ok := targetSet[ip]; ok {
					targetShreds += int64(count)
				}
				for base, ips := range baseIps {
					if slices.Contains(ips, ip) {
						baseShreds[base] += int64(count)
					}
				}
			}
			otherShreds := totalShreds - targetShreds
			if totalShreds == 0 {
				r.log.Info("The num of shreds is 0 within 1min")
			} else {
				r.log.Infof("Total seen shred in 1min: {From:targets, Nums:%d}, {From:others, Nums:%d}", targetShreds, otherShreds)
			}
			r.mp = make(map[string]int)
			r.mx.Unlock()
		}
	}()
}

type firstShredInfo struct {
	targetRecvTime    *time.Time
	baseRecvTime      map[string]*time.Time
	nonTargetRecvTime *time.Time
}
type FirstShredRecorder struct {
	mp  map[string]*firstShredInfo
	mx  sync.Mutex
	log *logrus.Logger
}

func NewFirstShredRecorder(lg *logrus.Logger) *FirstShredRecorder {
	return &FirstShredRecorder{
		mp:  make(map[string]*firstShredInfo),
		mx:  sync.Mutex{},
		log: lg,
	}
}

func (r *FirstShredRecorder) AddShred(srcIp string, shred *solana.PartialShred, isTarget bool, base string) {
	key := fmt.Sprintf("%d:%d", shred.Slot, shred.Index)
	now := time.Now()

	r.mx.Lock()
	defer r.mx.Unlock()

	info, exists := r.mp[key]
	if !exists {
		info = &firstShredInfo{nil, make(map[string]*time.Time), nil}
		r.mp[key] = info
	}
	if isTarget {
		if info.targetRecvTime == nil || now.Before(*info.targetRecvTime) {
			info.targetRecvTime = &now
			r.log.Debugf("recv slot %d shred index %d from target at %s from %s ", shred.Slot, shred.Index, now.String(), srcIp)
		}
	} else if base != "" {
		if info.baseRecvTime[base] == nil || now.Before(*info.baseRecvTime[base]) {
			info.baseRecvTime[base] = &now
			r.log.Debugf("recv slot %d shred index %d from %s at %s from %s ", shred.Slot, shred.Index, base, now.String(), srcIp)
		}
	} else {
		if info.nonTargetRecvTime == nil || now.Before(*info.nonTargetRecvTime) {
			info.nonTargetRecvTime = &now
			r.log.Debugf("recv slot %d shred index %d from non target at %s from %s ", shred.Slot, shred.Index, now.String(), srcIp)
		}
	}
}

func computeQuantiles(data []time.Duration, quantiles []float64) map[float64]time.Duration {
	if len(data) == 0 {
		return map[float64]time.Duration{}
	}
	sort.Slice(data, func(i, j int) bool {
		return data[i] > data[j]
	})

	result := make(map[float64]time.Duration)
	for _, q := range quantiles {
		idx := int(float64(len(data)-1) * q)
		result[q] = data[idx]
	}
	return result
}

func isNilTime(baseRecvTimes map[string]*time.Time) bool {
	for _, recvTime := range baseRecvTimes {
		if recvTime != nil {
			return false
		}
	}
	return true
}

// Get which src has the earliest shred recv time
func earliestTime(targetTime *time.Time, otherTime *time.Time, baseRecvTimes map[string]*time.Time) string {
	var earliestTime time.Time
	var earliestKey string
	for base, recvTime := range baseRecvTimes {
		if earliestTime.IsZero() || recvTime != nil && recvTime.Before(earliestTime) {
			earliestTime = *recvTime
			earliestKey = base
		}
	}
	if earliestTime.IsZero() || targetTime != nil && targetTime.Before(earliestTime) {
		earliestTime = *targetTime
		earliestKey = metrics.TARGET_KEY
	}
	if earliestTime.IsZero() || otherTime != nil && otherTime.Before(earliestTime) {
		earliestTime = *otherTime
		earliestKey = metrics.OTHER_KEY
	}
	return earliestKey
}

func (r *FirstShredRecorder) FirstShredStatics() {
	go func() {

		for {
			fmt.Println("running benchmark test for  a minute")
			time.Sleep(1 * time.Minute)

			r.mx.Lock()
			var totalShreds, targetFirst, otherFirst int64
			var baseShredFirst = make(map[string]int64)
			var leadDurations = make(map[string][]time.Duration)
			var diffDurations = make(map[string][]time.Duration)

			for _, info := range r.mp {
				if info.targetRecvTime != nil || info.nonTargetRecvTime != nil || !isNilTime(info.baseRecvTime) {
					totalShreds++
				}
				earliestKey := earliestTime(info.targetRecvTime, info.nonTargetRecvTime, info.baseRecvTime)
				switch earliestKey {
				case metrics.TARGET_KEY:
					targetFirst++
				case metrics.OTHER_KEY:
					otherFirst++
				default:
					baseShredFirst[earliestKey]++
				}

				if info.targetRecvTime != nil && info.nonTargetRecvTime != nil && info.targetRecvTime.Before(*info.nonTargetRecvTime) {
					leadDurations[metrics.OTHER_KEY] = append(leadDurations[metrics.OTHER_KEY], info.nonTargetRecvTime.Sub(*info.targetRecvTime))
				}

				if info.targetRecvTime != nil && info.nonTargetRecvTime != nil {
					diffDurations[metrics.OTHER_KEY] = append(diffDurations[metrics.OTHER_KEY], info.nonTargetRecvTime.Sub(*info.targetRecvTime))
				}
				for base := range info.baseRecvTime {
					if info.targetRecvTime != nil && info.baseRecvTime[base] != nil && info.targetRecvTime.Before(*info.baseRecvTime[base]) {
						leadDurations[base] = append(leadDurations[base], info.baseRecvTime[base].Sub(*info.targetRecvTime))
					}

					if info.targetRecvTime != nil && info.baseRecvTime[base] != nil {
						diffDurations[base] = append(diffDurations[base], info.baseRecvTime[base].Sub(*info.targetRecvTime))
					}
				}
			}

			r.mp = make(map[string]*firstShredInfo) //clear
			baseString := fmt.Sprintf("First seen shred in 1min: {From:targets, Nums:%d, Percent:%.1f%%}, {From:others, Nums:%d, Percent:%.1f%%}",
				targetFirst,
				float64(targetFirst)/float64(totalShreds)*100,
				otherFirst,
				float64(otherFirst)/float64(totalShreds)*100)
			// Print first seen stats for every base
			for base := range baseShredFirst {
				baseString = baseString + fmt.Sprintf(", {From:%s, Nums:%d, Percent:%.1f%%}", base, baseShredFirst[base], float64(baseShredFirst[base])/float64(totalShreds)*100)
			}
			fmt.Println(baseString)
			r.log.Info(baseString)
			r.mx.Unlock()
			metrics.FirstShred.WithLabelValues("relay").Set(float64(targetFirst))
			metrics.FirstShred.WithLabelValues(metrics.OTHER_KEY).Set(float64(otherFirst))
			for base := range baseShredFirst {
				metrics.FirstShred.WithLabelValues(base).Set(float64(baseShredFirst[base]))
			}
			for base := range leadDurations {
				if len(leadDurations[base]) > 0 {
					quantiles := []float64{0.01, 0.05, 0.1, 0.25, 0.5, 0.75, 0.8, 0.9, 0.95, 0.99}
					q := computeQuantiles(leadDurations[base], quantiles)
					r.log.Infof("Target-led shred lead time (n=%d) against %s: P1=%s, P5=%s, P10=%s, P25=%s, P50=%s, P75=%s, P80=%s, P90=%s, P95=%s, P99=%s",
						len(leadDurations[base]),
						base,
						q[0.01], q[0.05], q[0.1], q[0.25], q[0.5], q[0.75], q[0.8], q[0.9], q[0.95], q[0.99],
					)
					fmt.Printf("Target-led shred lead time (n=%d) against %s: P1=%s, P5=%s, P10=%s, P25=%s, P50=%s, P75=%s, P80=%s, P90=%s, P95=%s, P99=%s\n",
						len(leadDurations[base]),
						base,
						q[0.01], q[0.05], q[0.1], q[0.25], q[0.5], q[0.75], q[0.8], q[0.9], q[0.95], q[0.99],
					)
					for _, quantile := range quantiles {
						metrics.ShredLeadQuantile.WithLabelValues(base, strconv.FormatFloat(quantile, 'f', 2, 64)).Set(float64(q[quantile].Microseconds()))
					}
					qdiff := computeQuantiles(diffDurations[base], quantiles)
					r.log.Infof("Target-diff shred diff time (n=%d) against %s: P1=%s, P5=%s, P10=%s, P25=%s, P50=%s, P75=%s, P80=%s, P90=%s, P95=%s, P99=%s",
						len(diffDurations[base]),
						base,
						qdiff[0.01], qdiff[0.05], qdiff[0.1], qdiff[0.25], qdiff[0.5], qdiff[0.75], qdiff[0.8], qdiff[0.9], qdiff[0.95], qdiff[0.99],
					)
					fmt.Printf("Target-diff shred diff time (n=%d) against %s: P1=%s, P5=%s, P10=%s, P25=%s, P50=%s, P75=%s, P80=%s, P90=%s, P95=%s, P99=%s\n",
						len(diffDurations[base]),
						base,
						qdiff[0.01], qdiff[0.05], qdiff[0.1], qdiff[0.25], qdiff[0.5], qdiff[0.75], qdiff[0.8], qdiff[0.9], qdiff[0.95], qdiff[0.99],
					)
					for _, quantile := range quantiles {
						metrics.ShredDiffQuantile.WithLabelValues(base, strconv.FormatFloat(quantile, 'f', 2, 64)).Set(float64(qdiff[quantile].Microseconds()))
					}
					if r.log.Level >= logrus.DebugLevel {
						// Log to a seprate file
						difflog, err := logger.New(&logger.LogConfig{
							LogFile: "./traffic_diff_detail_" + time.Now().Format("2006-01-02 15:04") + ".log",
							Level:   "debug",
						})
						if err != nil {
							r.log.Errorf("error create debug log for diff file at %s", time.Now().Format("2006-01-02 15:04"))
							continue
						}
						go func() {
							for i, diff := range diffDurations[base] {
								difflog.WithFields(logrus.Fields{
									"index":    i,
									"base":     base,
									"diffTime": diff,
								}).Debug("diff time")
							}
						}()
					}

				} else {
					r.log.Infof("No target-led shred against %s with measurable lead time in this round", base)
				}
			}
		}
	}()
}
