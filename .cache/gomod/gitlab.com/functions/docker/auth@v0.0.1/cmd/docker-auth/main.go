package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
	"strings"

	"gitlab.com/functions/docker/auth"
)

type logLevel int

const (
	levelInfo logLevel = iota
	levelDebug
)

func parseLogLevel(val string) logLevel {
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "debug":
		return levelDebug
	default:
		return levelInfo
	}
}

var currentLogLevel logLevel

func logInfo(format string, args ...any) {
	log.Printf(format, args...)
}

func logDebug(format string, args ...any) {
	if currentLogLevel >= levelDebug {
		log.Printf(format, args...)
	}
}

func run(args []string, getenv func(string) string) error {
	logDebug("starting docker-auth with args: %v", args)

	fs := flag.NewFlagSet("docker-auth", flag.ContinueOnError)

	registry := fs.String("registry", "", "registry URL")
	username := fs.String("username", "", "username for auth type")
	helperName := fs.String("helper-name", "", "credential helper name")
	storeName := fs.String("store-name", "", "default credential store name")
	configPath := fs.String("config", "", "path to existing config.json (default: ~/.docker/config.json)")
	outputFile := fs.String("output-file", "", "path to write output JSON")
	exportFile := fs.String("export-file", "", "path to write export JSON")

	if err := fs.Parse(args); err != nil {
		return err
	}

	logDebug("parsed flags - registry: %q, username: %q, helper-name: %q, store-name: %q",
		*registry, *username, *helperName, *storeName)
	logDebug("config path: %q, output-file: %q, export-file: %q",
		*configPath, *outputFile, *exportFile)

	cfgPath := *configPath
	if cfgPath == "" {
		homeDir := getenv("HOME")
		cfgPath = filepath.Join(homeDir, ".docker", "config.json")
		logDebug("using default config path: %s (HOME=%s)", cfgPath, homeDir)
	}

	password := getenv("DOCKER_PASSWORD")
	logDebug("DOCKER_PASSWORD present: %t", strings.TrimSpace(password) != "")

	return auth.Run(auth.Params{
		ConfigPath: cfgPath,
		Registry:   *registry,
		Username:   *username,
		Password:   password,
		HelperName: *helperName,
		StoreName:  *storeName,
		OutputFile: *outputFile,
		ExportFile: *exportFile,
	})
}

func main() {
	log.SetFlags(0)

	currentLogLevel = parseLogLevel(os.Getenv("CI_FUNCS_LOG_LEVEL"))

	if err := run(os.Args[1:], os.Getenv); err != nil {
		logInfo("error: %v", err)
		os.Exit(1)
	}
}
