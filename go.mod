module github.com/yourorg/api-gateway

go 1.23

require (
	github.com/gofiber/fiber/v2 v2.52.5
	github.com/gofiber/adaptor/v2 v2.2.1
	github.com/prometheus/client_golang v1.20.5
	github.com/spf13/viper v1.19.0
	github.com/golang-jwt/jwt/v5 v5.2.1
	go.uber.org/zap v1.27.0
	go.opentelemetry.io/otel v1.31.0
	go.opentelemetry.io/otel/trace v1.31.0
	go.opentelemetry.io/otel/sdk v1.31.0
	go.opentelemetry.io/otel/exporters/prometheus v0.53.0
	github.com/redis/go-redis/v9 v9.7.0
	github.com/fsnotify/fsnotify v1.7.0
	github.com/stretchr/testify v1.9.0
	gopkg.in/yaml.v3 v3.0.1
)
