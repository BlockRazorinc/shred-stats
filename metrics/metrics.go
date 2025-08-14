package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	ShredDiffQuantile = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "shred_stream_shred_diff_quantile",
			Help: "shred diff in microseconds in last minute",
		},
		[]string{"base", "quantile"},
	)
	ShredLeadQuantile = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "shred_stream_shred_lead_quantile",
			Help: "shred lead in microseconds in last minute",
		},
		[]string{"base", "quantile"},
	)
	FirstShred = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "shred_stream_first_shred",
			Help: "shred first seen in the last minute",
		},
		[]string{"src"},
	)
)

const (
	TARGET_KEY = "target"
	OTHER_KEY  = "other"
)
