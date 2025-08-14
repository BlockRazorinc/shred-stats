package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"blockrazor.co/wutb/shred-stats/cache"
	"blockrazor.co/wutb/shred-stats/logger"
	"blockrazor.co/wutb/shred-stats/stats"
	"blockrazor.co/wutb/shred-stats/udp"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"
)

const (
	logLevelFlag        = "log-level"
	logFileLevelFlag    = "log-file-level"
	logMaxSizeFlag      = "log-max-size"
	logMaxBackupsFlag   = "log-max-backups"
	logMaxAgeFlag       = "log-max-age"
	targetPortFlag      = "target-port"
	portFlag            = "port"
	isFilterAddrFlag    = "is-filter-addr"
	targetIpFiltersFlag = "target-ip-filters"
	baseIpFiltersFlag   = "base-ip-filters"
	metricsAddrFlag     = "metrics-addr"
	bufferSize          = 1000
)

var log *logrus.Logger

func main() {
	var app = cli.App{
		Name: "solana_traffic_stats",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: logLevelFlag, Value: "info", Usage: "Stdout log level"},
			&cli.StringFlag{Name: logFileLevelFlag, Value: "info", Usage: "Logfile log level"},
			&cli.IntFlag{Name: logMaxSizeFlag, Value: 100, Usage: "Max logfile size MB"},
			&cli.IntFlag{Name: logMaxBackupsFlag, Value: 10, Usage: "Max logfile backups"},
			&cli.IntFlag{Name: logMaxAgeFlag, Value: 10, Usage: "Logfile max age"},
			&cli.IntFlag{Name: targetPortFlag, Usage: "specify target shred stream port(required for non addr filter mode)"},
			&cli.IntSliceFlag{Name: portFlag, Required: true, Usage: "Inbound network ports"},
			&cli.StringFlag{Name: targetIpFiltersFlag, Usage: "filter Target shred by ips recv from certain port(e.g. 1.1.1.1-8000,2.2.2.2-8001)"},
			&cli.StringFlag{Name: baseIpFiltersFlag, Usage: "filter base shred by ips from certain port and name the base(e.g. jito:1.1.1.1-8000, bloxroute:2.2.2.2-8001)"},
			&cli.StringFlag{Name: metricsAddrFlag, Value: ":2112", Usage: "metric server addr(e.g. :2112)"},
			&cli.BoolFlag{Name: isFilterAddrFlag, Usage: "if filter shred src addr"},
		},
		Action: func(c *cli.Context) error {
			rawIps := c.String(targetIpFiltersFlag)
			targetIps := strings.Split(rawIps, ",")
			for i := range targetIps {
				targetIps[i] = strings.TrimSpace(targetIps[i])
			}
			baseIps := make(map[string][]string)
			rawBaseIpInfos := c.String(baseIpFiltersFlag)
			if rawBaseIpInfos != "" {
				baseIpInfos := strings.Split(rawBaseIpInfos, ",")
				for _, baseIpInfo := range baseIpInfos {
					baseIpDetail := strings.Split(baseIpInfo, ":")
					if len(baseIpDetail) != 2 {
						return fmt.Errorf("wrong base ip format")
					}
					baseIps[baseIpDetail[0]] = append(baseIps[baseIpDetail[0]], baseIpDetail[1])
				}
			}
			return run(
				c.String(logLevelFlag),
				c.String(logFileLevelFlag),
				c.Int(logMaxSizeFlag),
				c.Int(logMaxBackupsFlag),
				c.Int(logMaxAgeFlag),
				c.IntSlice(portFlag),
				c.Int(targetPortFlag),
				targetIps,
				c.String(metricsAddrFlag),
				baseIps,
				c.Bool(isFilterAddrFlag),
			)
		},
	}

	err := app.Run(os.Args)
	if err != nil {
		if log != nil {
			log.Errorf("run traffic-stats, err:%v", err)
		} else {
			log.Errorf("Error initializing logger:%v", err)
		}
		return
	}
}

func run(
	logLevel string,
	logFileLevel string,
	logMaxSize int,
	logMaxBackups int,
	logMaxAge int,
	ports []int,
	targetPort int,
	targetIpFilters []string,
	metricsAddr string,
	baseIpFilters map[string][]string,
	isFilterAddr bool,
) error {
	// Init logger
	loggerConfig := &logger.LogConfig{
		Level:      logLevel,              // Log level
		FileLevel:  logFileLevel,          // Only write to file
		MaxSize:    logMaxSize,            // Log file size 10MB
		MaxBackups: logMaxBackups,         // Max backups
		MaxAge:     logMaxAge,             // Log file max age
		LogFile:    "./traffic_stats.log", // Log file path
	}
	log, err := logger.New(loggerConfig)
	if err != nil {
		log.Fatalf("log init failed, err:%v", err)
		return err
	}

	var (
		ctx, cancel = context.WithCancel(context.Background())
		sig         = make(chan os.Signal, 1)
	)

	// Add metric server
	http.Handle("/metrics", promhttp.Handler())
	httpServer := &http.Server{
		Addr: metricsAddr,
	}
	// Start HTTP server
	go func() {
		err := httpServer.ListenAndServe()
		if !errors.Is(err, http.ErrServerClosed) {
			log.Error("Metric server error:", err)
		}
		log.Info("Stop sering new connection")
	}()
	// Init cache
	var alterKeyCache = cache.NewAlterKey(time.Second * 5)
	var targetSrcs []string
	var baseSrcs = make(map[string][]string)
	if !isFilterAddr {
		if targetPort == 0 {
			cancel()
			return fmt.Errorf("REQUIRE TARGET PORT NUMBER")
		}
		targetSrcs = []string{strconv.Itoa(targetPort)}
		for _, port := range ports {
			baseSrcs[strconv.Itoa(port)] = []string{strconv.Itoa(port)}
		}
		ports = append(ports, targetPort)
	} else {
		targetSrcs = targetIpFilters
		baseSrcs = baseIpFilters
	}
	// Capture packet and analyze
	totalRecorder := stats.NewShredsBySrcRecorder(log)
	totalRecorder.TotalShredsStatics(targetSrcs, baseSrcs)
	firstRecorder := stats.NewFirstShredRecorder(log)
	firstRecorder.FirstShredStatics()
	serverFds := make([]*udp.FDConn, 0, 10)
	for _, port := range ports {
		serverFd, err := udp.Server(port)
		if err != nil {
			cancel()
			return err
		}
		serverFds = append(serverFds, serverFd)
	}
	shredFilters := make([]stats.ShredFilter, 0, 10)
	// Init server
	s := stats.Server{
		Ctx:           ctx,
		AlterKeyCache: alterKeyCache,
		TotalRecorder: totalRecorder,
		FirstRecorder: firstRecorder,
		ShredFilters:  shredFilters,
		Lg:            log,
		IsFilterAddr:  isFilterAddr,
	}
	for _, serverFd := range serverFds {
		fmt.Printf("listen on fd port %d \n", serverFd.Port)
		go s.ReceiveShredFromUdp(serverFd, targetSrcs, baseSrcs)
	}

	<-sig
	log.Info("main: received interrupt signal")
	cancel()
	<-time.After(time.Millisecond)
	shutdownCtx, shutdownRelease := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownRelease()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("HTTP shutdown error: %v", err)
		return err
	}
	fmt.Print("Graceful shutdown complete.")
	return nil
}
