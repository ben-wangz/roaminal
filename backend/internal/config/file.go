package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

func loadFile(path string) (fileConfig, bool, []string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return fileConfig{}, false, nil, nil
	}
	if err != nil {
		return fileConfig{}, false, nil, fmt.Errorf("read config: %w", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fileConfig{}, false, nil, fmt.Errorf("parse config: %w", err)
	}
	for key := range raw {
		if !allowedFileKeys[key] && !removedFileKeys[key] {
			return fileConfig{}, false, nil, fmt.Errorf("unknown config field %q", key)
		}
	}
	var removed []string
	for key := range removedFileKeys {
		if _, ok := raw[key]; ok {
			removed = append(removed, key)
		}
		delete(raw, key)
	}
	known, err := json.Marshal(raw)
	if err != nil {
		return fileConfig{}, false, nil, fmt.Errorf("parse config: %w", err)
	}
	data = known
	var values fileConfig
	if err := json.Unmarshal(data, &values); err != nil {
		return fileConfig{}, false, nil, fmt.Errorf("decode config: %w", err)
	}
	return values, true, removed, nil
}

func applyFile(c *Config, v fileConfig) error {
	if v.Host != nil {
		c.Host = *v.Host
	}
	if v.Port != nil {
		c.Port = *v.Port
	}
	if v.Password != nil {
		c.Password = *v.Password
	}
	if v.WebsocketPingInterval != nil {
		d, err := time.ParseDuration(*v.WebsocketPingInterval)
		if err != nil {
			return fmt.Errorf("websocketPingInterval: %w", err)
		}
		c.WebsocketPingInterval = d
	}
	if v.ScrollbackLines != nil {
		c.ScrollbackLines = *v.ScrollbackLines
	}
	if v.MaxConnectionInstances != nil {
		c.MaxConnectionInstances = *v.MaxConnectionInstances
	}
	if v.MaxClientsPerConnectionInstance != nil {
		c.MaxClientsPerConnectionInstance = *v.MaxClientsPerConnectionInstance
	}
	if v.Debug != nil {
		c.Debug = *v.Debug
	}
	if v.AcceptTerms != nil {
		c.AcceptTerms = *v.AcceptTerms
	}
	if v.InitialCwd != nil {
		c.InitialCwd = *v.InitialCwd
	}
	if v.AuthAccessTTL != nil {
		d, err := time.ParseDuration(*v.AuthAccessTTL)
		if err != nil {
			return fmt.Errorf("authAccessTTL: %w", err)
		}
		c.AuthAccessTTL = d
	}
	if v.AuthRefreshTTL != nil {
		d, err := time.ParseDuration(*v.AuthRefreshTTL)
		if err != nil {
			return fmt.Errorf("authRefreshTTL: %w", err)
		}
		c.AuthRefreshTTL = d
	}
	if v.AuthMaxAttempts != nil {
		c.AuthMaxAttempts = *v.AuthMaxAttempts
	}
	if v.ClientDiagnosticsEnabled != nil {
		c.ClientDiagnosticsEnabled = *v.ClientDiagnosticsEnabled
	}
	if v.FrontendDir != nil {
		c.FrontendDir = *v.FrontendDir
	}
	if v.WebPushVAPIDPublicKey != nil {
		c.WebPushVAPIDPublicKey = *v.WebPushVAPIDPublicKey
	}
	if v.WebPushVAPIDPrivateKey != nil {
		c.WebPushVAPIDPrivateKey = *v.WebPushVAPIDPrivateKey
	}
	if v.WebPushSubject != nil {
		c.WebPushSubject = *v.WebPushSubject
	}
	if v.FilesystemImagePreviewCacheDir != nil {
		c.FilesystemImagePreviewCacheDir = *v.FilesystemImagePreviewCacheDir
	}
	if v.FilesystemImagePreviewCacheTargetMiB != nil {
		c.FilesystemImagePreviewCacheTargetMiB = *v.FilesystemImagePreviewCacheTargetMiB
	}
	if v.FilesystemImagePreviewCacheMaxAge != nil {
		d, err := time.ParseDuration(*v.FilesystemImagePreviewCacheMaxAge)
		if err != nil {
			return fmt.Errorf("filesystemImagePreviewCacheMaxAge: %w", err)
		}
		c.FilesystemImagePreviewCacheMaxAge = d
	}
	if v.FilesystemImagePreviewCacheCleanupInterval != nil {
		d, err := time.ParseDuration(*v.FilesystemImagePreviewCacheCleanupInterval)
		if err != nil {
			return fmt.Errorf("filesystemImagePreviewCacheCleanupInterval: %w", err)
		}
		c.FilesystemImagePreviewCacheCleanupInterval = d
	}
	if v.FilesystemImagePreviewMaxConversions != nil {
		c.FilesystemImagePreviewMaxConversions = *v.FilesystemImagePreviewMaxConversions
	}
	if v.FilesystemImagePreviewMaxSourceMiB != nil {
		c.FilesystemImagePreviewMaxSourceMiB = *v.FilesystemImagePreviewMaxSourceMiB
	}
	if v.FilesystemImagePreviewMaxOutputMiB != nil {
		c.FilesystemImagePreviewMaxOutputMiB = *v.FilesystemImagePreviewMaxOutputMiB
	}
	if v.FilesystemImagePreviewMaxStaticPixels != nil {
		c.FilesystemImagePreviewMaxStaticPixels = *v.FilesystemImagePreviewMaxStaticPixels
	}
	if v.FilesystemImagePreviewMaxFrames != nil {
		c.FilesystemImagePreviewMaxFrames = *v.FilesystemImagePreviewMaxFrames
	}
	if v.FilesystemImagePreviewMaxAnimatedPixels != nil {
		c.FilesystemImagePreviewMaxAnimatedPixels = *v.FilesystemImagePreviewMaxAnimatedPixels
	}
	if v.FilesystemImagePreviewConversionTimeout != nil {
		d, err := time.ParseDuration(*v.FilesystemImagePreviewConversionTimeout)
		if err != nil {
			return fmt.Errorf("filesystemImagePreviewConversionTimeout: %w", err)
		}
		c.FilesystemImagePreviewConversionTimeout = d
	}
	return nil
}
