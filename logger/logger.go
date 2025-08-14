package logger

import (
	"fmt"
	"os"
	"strings"

	"github.com/fatih/color"
	"github.com/natefinch/lumberjack"
	"github.com/sirupsen/logrus"
)

// LogConfig holds the configuration for the logger.
type LogConfig struct {
	Level      string
	FileLevel  string
	MaxSize    int
	MaxBackups int
	MaxAge     int
	LogFile    string
}

type CustomFormatter struct{}

// Define the output format of log
func (f *CustomFormatter) Format(entry *logrus.Entry) ([]byte, error) {
	return []byte(fmt.Sprintf("%s\n", entry.Message)), nil
}

type MicrosecondTextFormatter struct {
	logrus.TextFormatter
}

func (f *MicrosecondTextFormatter) Format(entry *logrus.Entry) ([]byte, error) {
	f.TimestampFormat = "2006-01-02T15:04:05.000000"
	return f.TextFormatter.Format(entry)
}

func New(c *LogConfig) (*logrus.Logger, error) {
	logger := logrus.New()

	// Set log level
	level, err := logrus.ParseLevel(c.Level)
	if err != nil {
		return nil, fmt.Errorf("invalid log level: %v", err)
	}
	logger.SetLevel(level)
	// Setup log file rotation
	logger.SetOutput(&lumberjack.Logger{
		Filename:   c.LogFile,
		MaxSize:    c.MaxSize,    // megabytes
		MaxBackups: c.MaxBackups, // number of backups
		MaxAge:     c.MaxAge,     // days
	})

	// Optionally, print to stdout
	if strings.ToLower(c.FileLevel) == "stdout" {
		logger.SetOutput(os.Stdout)
	}
	logger.SetFormatter(&CustomFormatter{})
	ShowCompanyName(logger)
	logger.SetFormatter(&MicrosecondTextFormatter{
		TextFormatter: logrus.TextFormatter{
			FullTimestamp: true, // 保留全时间戳（包括日期）
		},
	})
	return logger, nil
}

func ShowCompanyName(log *logrus.Logger) {
	logo, err := os.ReadFile("logger/logo.txt")
	if err != nil {
		log.Fatalf("无法读取logo文件: %v", err)
	}

	c := color.New(color.FgBlue)
	coloredArt := c.Sprint(string(logo))
	fmt.Println(coloredArt)
	log.Info(string(logo))
}
