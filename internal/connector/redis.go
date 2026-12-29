package connector

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Eilo-Dit/Tunno/internal/model"
)

func (m *Manager) openRedis(
	conn model.ConnectionWithSecret,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) *redis.Client {
	dbIdx := optInt(conn.Options, "db", 0)
	if conn.DatabaseName != "" {
		if parsed, err := strconv.Atoi(strings.TrimSpace(conn.DatabaseName)); err == nil && parsed >= 0 {
			dbIdx = parsed
		}
	}
	opts := &redis.Options{
		Addr: targetAddr(conn.Connection), Username: conn.Username, Password: conn.Secret.Password,
		DB: dbIdx, DialTimeout: defaultDialTimeout, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, PoolSize: 2,
	}
	if optBool(conn.Options, "tls", false) {
		opts.TLSConfig = buildTLSConfig(conn.Options, conn.Host)
	}
	if conn.BastionID != "" || m.shouldUseProxy(conn) {
		opts.Dialer = func(dctx context.Context, network, addr string) (net.Conn, error) {
			return m.DialViaBastion(dctx, conn, resolver, network, addr)
		}
	}
	return redis.NewClient(opts)
}

func (m *Manager) testRedis(
	ctx context.Context, conn model.ConnectionWithSecret,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) error {
	rdb := m.openRedis(conn, resolver)
	defer rdb.Close()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("redis ping: %w", err)
	}
	return nil
}

func (m *Manager) RedisExec(
	ctx context.Context, conn model.ConnectionWithSecret, args []string,
	resolver func(id string) (*model.ConnectionWithSecret, error),
) (*model.RedisResult, error) {
	if len(args) == 0 {
		return nil, errors.New("redis command arguments cannot be empty")
	}
	start := time.Now()
	rdb := m.openRedis(conn, resolver)
	defer rdb.Close()

	cmdArgs := make([]any, len(args))
	for i, a := range args {
		cmdArgs[i] = a
	}
	val, err := rdb.Do(ctx, cmdArgs...).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return &model.RedisResult{Formatted: "(nil)", DurationMs: time.Since(start).Milliseconds()}, nil
		}
		return nil, fmt.Errorf("redis exec %s: %w", args[0], err)
	}
	return &model.RedisResult{
		Value: val, Formatted: formatRedisValue(val, 0), DurationMs: time.Since(start).Milliseconds(),
	}, nil
}

func formatRedisValue(v any, indent int) string {
	if v == nil {
		return "(nil)"
	}
	prefix := strings.Repeat("  ", indent)
	switch val := v.(type) {
	case string:
		return val
	case []byte:
		return string(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(val)
	case []any:
		if len(val) == 0 {
			return "(empty array)"
		}
		var sb strings.Builder
		for i, item := range val {
			if i > 0 {
				sb.WriteByte('\n')
			}
			fmt.Fprintf(&sb, "%s%d) %s", prefix, i+1, formatRedisValue(item, indent+1))
		}
		return sb.String()
	case map[any]any:
		if len(val) == 0 {
			return "(empty map)"
		}
		var sb strings.Builder
		i := 0
		for k, mv := range val {
			if i > 0 {
				sb.WriteByte('\n')
			}
			fmt.Fprintf(&sb, "%s%v => %s", prefix, k, formatRedisValue(mv, indent+1))
			i++
		}
		return sb.String()
	default:
		return fmt.Sprintf("%v", val)
	}
}
