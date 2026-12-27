package server

import (
	"context"
	"log"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/refdata"
)

// Boot is how both server programs start: Load, then the last log is
// reopened. It does not start serving.
func Boot(cfgPath, dataDir string) (*Server, error) {
	s, err := Load(cfgPath, dataDir)
	if err != nil {
		return nil, err
	}
	if path := s.Config().Log; path != "" {
		if err := s.OpenLog(path); err != nil {
			log.Printf("openlog-server: reopening %s: %v", path, err)
		}
	}
	return s, nil
}

// Load makes a server with no log open: it reads the configuration at
// cfgPath, downloads missing reference files (country files, call
// database) into dataDir (or the configured data folder) and loads them.
func Load(cfgPath, dataDir string) (*Server, error) {
	cfg, err := LoadConfig(cfgPath)
	if err != nil {
		return nil, err
	}
	if dataDir == "" {
		dataDir = cfg.DataDir
	}
	dir := app.ResolveDataDir(dataDir, cfgPath)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	done, err := app.FetchReferenceData(ctx, dir, 0)
	cancel()
	refdata.LogResult("openlog-server: ", done, err)
	data, err := app.LoadData(dir, app.ContestDir(cfgPath))
	if err != nil {
		return nil, err
	}
	if note := data.MissingNote(); note != "" {
		log.Print("openlog-server: ", note)
	}
	return New(cfgPath, data)
}
