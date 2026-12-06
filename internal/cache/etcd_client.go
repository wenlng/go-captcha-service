/**
 * @Author Awen
 * @Date 2025/04/04
 * @Email wengaolng@gmail.com
 **/

package cache

import (
	"context"
	"fmt"
	"strings"
	"time"

	clientv3 "go.etcd.io/etcd/client/v3"
)

// EtcdClient implements the Cache interface for etcd
type EtcdClient struct {
	client *clientv3.Client
	prefix string
	ttl    time.Duration
}

// NewEtcdClient ..
func NewEtcdClient(addrs, prefix string, ttl time.Duration, username, password string) (*EtcdClient, error) {
	endpoints := strings.Split(addrs, ",")
	for i := range endpoints {
		endpoints[i] = strings.TrimSpace(endpoints[i])
	}

	client, err := clientv3.New(clientv3.Config{
		Endpoints:            endpoints,
		DialTimeout:          5 * time.Second,
		DialKeepAliveTime:    30 * time.Second,
		DialKeepAliveTimeout: 5 * time.Second,
		Username:             username,
		Password:             password,
		RejectOldCluster:     false,
		PermitWithoutStream:  true,
	})
	if err != nil {
		return nil, err
	}
	return &EtcdClient{client: client, prefix: prefix, ttl: ttl}, nil
}

// GetCache retrieves a value from etcd
func (c *EtcdClient) GetCache(ctx context.Context, key string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	key = c.prefix + key
	resp, err := c.client.Get(ctx, key)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("etcd get timeout: %v", err)
		}
		return "", fmt.Errorf("etcd get error: %v", err)
	}
	if len(resp.Kvs) == 0 {
		return "", nil
	}
	return string(resp.Kvs[0].Value), nil
}

// GetDelCache atomically retrieves and removes a value from etcd
func (c *EtcdClient) GetDelCache(ctx context.Context, key string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	key = c.prefix + key
	resp, err := c.client.Delete(ctx, key, clientv3.WithPrevKV())
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("etcd getdel timeout: %v", err)
		}
		return "", fmt.Errorf("etcd getdel error: %v", err)
	}
	if len(resp.PrevKvs) == 0 {
		return "", nil
	}
	return string(resp.PrevKvs[0].Value), nil
}

// SetCache stores a value in etcd. The key is attached to its own lease with
// the configured TTL, so etcd removes it when the TTL expires.
func (c *EtcdClient) SetCache(ctx context.Context, key, value string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	key = c.prefix + key
	ttl := int64(c.ttl / time.Second)
	if ttl < 1 {
		ttl = 1
	}
	lease, err := c.client.Grant(ctx, ttl)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("etcd lease grant timeout: %v", err)
		}
		return fmt.Errorf("etcd lease grant error: %v", err)
	}

	_, err = c.client.Put(ctx, key, value, clientv3.WithLease(lease.ID))
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("etcd put timeout: %v", err)
		}
		return fmt.Errorf("etcd put error: %v", err)
	}
	return nil
}

// DeleteCache ..
func (c *EtcdClient) DeleteCache(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	key = c.prefix + key
	_, err := c.client.Delete(ctx, key)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("etcd delete timeout: %v", err)
		}
		return fmt.Errorf("etcd delete error: %v", err)
	}
	return nil
}

// Close ..
func (c *EtcdClient) Close() error {
	return c.client.Close()
}
