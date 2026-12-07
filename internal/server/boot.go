package server

import (
	"context"
	"log"
	"time"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/refdata"
)

// Boot is how both server programs start: it reads the configuration at
// cfgPath, downloads missing reference files (country files, call
// database) into dataDir (or the configured data folder), loads them and
// reopens the last log. It does not start serving.
func Boot(cfgPath, dataDir string) (*Server, error) {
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
	s, err := New(cfgPath, data)
	if err != nil {
		return nil, err
	}
	if cfg.Log != "" {
		if err := s.OpenLog(cfg.Log); err != nil {
			log.Printf("openlog-server: reopening %s: %v", cfg.Log, err)
		}
	}
	return s, nil
}
