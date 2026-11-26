package storage

import "errors"

// Config configures the active CAS backend ("local" or "s3").
type Config struct {
	Driver    string
	LocalRoot string
	S3Bucket  string
	S3Region  string
	S3Endpoint string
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
		return nil, errors.New("s3 CAS adapter requires configuring MinIO/S3 credentials and Phase 2 S3 client module")
	default:
		return nil, errors.New("unsupported storage driver: " + cfg.Driver)
	}
}
