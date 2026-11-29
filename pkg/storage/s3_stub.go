package storage

import "errors"

// Config configures the active CAS backend ("local" or "s3").
type Config struct {
	Driver         string
	LocalRoot      string
	S3Bucket       string
	S3Region       string
	S3Endpoint     string
	S3AccessKey    string
	S3SecretKey    string
	S3SessionToken string
	S3UsePathStyle *bool
}

// NewStore instantiates the configured CASStore backend.
func NewStore(cfg Config) (CASStore, error) {
	switch cfg.Driver {
	case "", "local":
		root := cfg.LocalRoot
		if root == "" {
			root = "./data/cas"
		}
		return NewLocalCAS(root)
	case "s3":
		return NewS3CAS(cfg)
	default:
		return nil, errors.New("unsupported storage driver: " + cfg.Driver)
	}
}
