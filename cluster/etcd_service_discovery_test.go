// Copyright (c) TFG Co. All Rights Reserved.
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

package cluster

import (
	"context"
	"math"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/topfreegames/pitaya/v2/config"
	"github.com/topfreegames/pitaya/v2/constants"
	"github.com/topfreegames/pitaya/v2/helpers"
	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"
)

var etcdSDTables = []struct {
	server *Server
}{
	{NewServer("frontend-1", "type1", true, map[string]string{"k1": "v1"})},
	{NewServer("backend-1", "type2", false, map[string]string{"k2": "v2"})},
	{NewServer("backend-2", "type3", false, nil)},
}

var etcdSDTablesMultipleServers = []struct {
	servers []*Server
}{
	{[]*Server{}},
	{[]*Server{
		NewServer("frontend-1", "type1", true, map[string]string{"k1": "v1"}),
		NewServer("backend-1", "type2", false, map[string]string{"k2": "v2"}),
		NewServer("backend-2", "type3", false, nil),
	}},
	{[]*Server{
		NewServer("frontend-1", "type2", true, map[string]string{"k1": "v1"}),
		NewServer("frontend-2", "type2", true, map[string]string{"k2": "v2"}),
		NewServer("frontend-3", "type2", true, map[string]string{"k1": "v1"}),
	}},
}

var etcdSDBlacklistTables = []struct {
	name                string
	server              *Server
	serversToAdd        []*Server
	serverTypeBlacklist []string
}{
	{
		name:   "test1",
		server: NewServer("frontend-1", "type1", true, nil),
		serversToAdd: []*Server{
			NewServer("frontend-1", "type1", true, nil),
		},
		serverTypeBlacklist: nil,
	},
	{
		name:   "test2",
		server: NewServer("frontend-1", "type1", true, nil),
		serversToAdd: []*Server{
			NewServer("backend-1", "type1", false, nil),
			NewServer("backend-2", "type2", false, nil),
			NewServer("backend-3", "type3", false, nil),
		},
		serverTypeBlacklist: []string{"type2"},
	},
	{
		name:   "test3",
		server: NewServer("frontend-1", "type1", true, nil),
		serversToAdd: []*Server{
			NewServer("backend-1", "type1", false, nil),
			NewServer("backend-2", "type2", false, nil),
			NewServer("backend-3", "type3", false, nil),
			NewServer("backend-4", "type4", false, nil),
		},
		serverTypeBlacklist: []string{"type1", "type4"},
	},
}

func getEtcdSD(t *testing.T, config config.EtcdServiceDiscoveryConfig, server *Server, cli *clientv3.Client) *etcdServiceDiscovery {
	t.Helper()
	appDieChan := make(chan bool)
	e, err := NewEtcdServiceDiscovery(config, server, appDieChan, cli)
	assert.NoError(t, err)
	return e.(*etcdServiceDiscovery)
}

func TestNewEtcdServiceDiscovery(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			assert.NotNil(t, e)
		})
	}
}

func TestEtcdSDBootstrapLease(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			err := e.grantLease()
			assert.NoError(t, err)
			assert.NotEmpty(t, e.leaseID)
		})
	}
}

func TestEtcdSDBootstrapLeaseError(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			err := e.grantLease()
			assert.Error(t, err)
		})
	}
}

func TestEtcdSDBootstrapServer(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			e.Init()
			err := e.bootstrapServer(table.server)
			assert.NoError(t, err)
			v, err := cli.Get(context.TODO(), getKey(table.server.ID, table.server.Type))
			assert.NoError(t, err)
			assert.NotNil(t, v)
			assert.Equal(t, 1, len(v.Kvs))
			generatedSv, ok := e.serverMapByID.Load(table.server.ID)
			assert.True(t, ok)
			assert.Equal(t, table.server, generatedSv)
			val := v.Kvs[0]
			assert.Equal(t, getKey(table.server.ID, table.server.Type), string(val.Key))
			assert.Equal(t, table.server.AsJSONString(), string(val.Value))
		})
	}
}

func TestEtcdSDDeleteServer(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			e.Init()
			err := e.bootstrapServer(table.server)
			assert.NoError(t, err)
			e.deleteServer(table.server.ID)
			e.serverMapByID.Delete(table.server.ID)
			generatedSv, ok := e.serverMapByID.Load(table.server.ID)
			assert.False(t, ok)
			assert.Nil(t, generatedSv)
			_, err = e.GetServersByType(table.server.Type)
			assert.EqualError(t, constants.ErrNoServersAvailableOfType, err.Error())
		})
	}
}

func TestEtcdSDGetKey(t *testing.T) {
	t.Parallel()
	tables := []struct {
		serverType string
		serverID   string
		ret        string
	}{
		{"type1", "id1", "servers/type1/id1"},
		{"t", "1", "servers/t/1"},
	}

	for _, table := range tables {
		t.Run(table.ret, func(t *testing.T) {
			assert.Equal(t, table.ret, getKey(table.serverID, table.serverType))
		})
	}
}

func TestEtcdSDDeleteLocalInvalidServers(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			invalidServer := &Server{
				ID:   "invalid",
				Type: "bla",
			}
			e.addServer(invalidServer)
			e.deleteLocalInvalidServers([]string{table.server.ID})
			inv, err := e.GetServer(invalidServer.ID)
			assert.EqualError(t, constants.ErrNoServerWithID, err.Error())
			assert.Nil(t, inv)
		})
	}
}

func TestEtcdSDGetServer(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			e.Init()
			e.bootstrapServer(table.server)
			sv, err := e.GetServer(table.server.ID)
			assert.NoError(t, err)
			assert.Equal(t, table.server, sv)
		})
	}
}

func TestEtcdSDGetServers(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTablesMultipleServers {
		config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
		c, cli := helpers.GetTestEtcd(t)
		defer c.Terminate(t)
		e := getEtcdSD(t, config, &Server{}, cli)
		e.Init()
		for _, server := range table.servers {
			e.bootstrapServer(server)
		}
		serverList := e.GetServers()
		var checkList []*Server
		checkList = append(table.servers, &Server{})
		assert.ElementsMatch(t, checkList, serverList)
	}
}

func TestEtcdSDInit(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			config.SyncServers.Interval = time.Duration(300 * time.Millisecond)
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			e.Init()
			// should set running
			assert.True(t, e.running)
			// should have a leaseid
			assert.NotEmpty(t, e.leaseID)
			// should register the server
			sv, err := e.GetServer(table.server.ID)
			assert.NoError(t, err)
			assert.Equal(t, table.server, sv)
			// should heartbeat and sync
			time.Sleep(50 * time.Millisecond)
			// TODO may be flaky
			helpers.ShouldEventuallyReturn(t, func() bool {
				return math.Abs(float64(time.Now().Unix()-e.lastSyncTime.Unix())) < 5
			}, true, 50*time.Millisecond, 2*time.Second)
		})
	}
}

func TestEtcdBeforeShutdown(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			e.Init()
			assert.True(t, e.running)
			e.BeforeShutdown()
			assert.True(t, e.running)
			_, err := cli.Revoke(context.TODO(), e.leaseID)
			assert.Error(t, err)
		})
	}
}

func TestEtcdShutdown(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			e.Init()
			assert.True(t, e.running)
			e.Shutdown()
			assert.False(t, e.running)
		})
	}
}

func TestEtcdWatchChangesAddNewServers(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			config.SyncServers.Interval = time.Duration(100 * time.Millisecond)
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			e.Init()
			e.running = true
			serversBefore, err := e.GetServersByType(table.server.Type)
			assert.NoError(t, err)
			assert.Equal(t, 1, len(serversBefore))
			newServer := &Server{
				ID:       "newID",
				Type:     table.server.Type,
				Frontend: false,
			}
			err = e.addServerIntoEtcd(newServer)
			assert.NoError(t, err)
			ss, err := getServerFromEtcd(e.cli, newServer.Type, newServer.ID)
			assert.NoError(t, err)
			assert.Equal(t, newServer, ss)
			helpers.ShouldEventuallyReturn(t, func() int {
				serversNow, _ := e.GetServersByType(table.server.Type)
				return len(serversNow)
			}, 2)
		})
	}
}

func TestEtcdWatchChangesDeleteServers(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			config.SyncServers.Interval = 100 * time.Millisecond
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			e.Init()
			e.running = true
			serversBefore, err := e.GetServersByType(table.server.Type)
			assert.NoError(t, err)
			assert.Equal(t, 1, len(serversBefore))
			newServer := &Server{
				ID:       "newID",
				Type:     table.server.Type,
				Frontend: false,
			}
			err = e.addServerIntoEtcd(newServer)
			assert.NoError(t, err)
			ss, err := getServerFromEtcd(e.cli, newServer.Type, newServer.ID)
			assert.NoError(t, err)
			assert.Equal(t, newServer, ss)
			helpers.ShouldEventuallyReturn(t, func() int {
				serversNow, _ := e.GetServersByType(table.server.Type)
				return len(serversNow)
			}, 2)
			_, err = cli.Delete(context.TODO(), getKey(newServer.ID, newServer.Type))
			assert.NoError(t, err)
			helpers.ShouldEventuallyReturn(t, func() int {
				serversNow, _ := e.GetServersByType(table.server.Type)
				return len(serversNow)
			}, 1)
		})
	}
}

func TestEtcdWatchChangesWithBlacklist(t *testing.T) {
	t.Parallel()
	for _, table := range etcdSDBlacklistTables {
		t.Run(table.name, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			config.SyncServers.Interval = 100 * time.Millisecond
			config.ServerTypesBlacklist = table.serverTypeBlacklist
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			e.Init()
			e.running = true

			serversBefore, err := e.GetServersByType(table.server.Type)
			assert.NoError(t, err)
			assert.Equal(t, 1, len(serversBefore))

			// Add all servers to ETCD
			for _, serverToAdd := range table.serversToAdd {
				_, err := cli.Put(
					context.TODO(),
					getKey(serverToAdd.ID, serverToAdd.Type),
					serverToAdd.AsJSONString(),
				)
				assert.NoError(t, err)
			}

			numRequiredServersInSd := func() int {
				num := 0
				for _, serverToAdd := range table.serversToAdd {
					if !e.isServerTypeBlacklisted(serverToAdd.Type) {
						num++
					}
				}
				return num + 1 // The server itself is always added to the cache, that's why we add one here
			}

			numServersInSd := func() int {
				num := 0

				_, err := e.GetServer(table.server.ID)
				if err == nil {
					num++
				}
				for _, serverToAdd := range table.serversToAdd {
					_, err := e.GetServer(serverToAdd.ID)
					if err == nil {
						num++
					}
				}
				return num
			}

			helpers.ShouldEventuallyReturn(t, numServersInSd, numRequiredServersInSd())
		})
	}
}

func TestParallelGetter(t *testing.T) {
	c, cli := helpers.GetTestEtcd(t)
	defer c.Terminate(t)

	serversToAdd := []*Server{
		NewServer("frontend-1", "type1", true, nil),
		NewServer("frontend-2", "type2", true, nil),
		NewServer("frontend-3", "type3", true, nil),
		NewServer("frontend-4", "type4", true, nil),
		NewServer("frontend-5", "type5", true, nil),
		NewServer("frontend-6", "type6", true, nil),
		NewServer("frontend-7", "type7", true, nil),
		NewServer("frontend-8", "type8", true, nil),
		NewServer("frontend-9", "type9", true, nil),
	}

	// Add server
	for _, serverToAdd := range serversToAdd {
		_, err := cli.Put(
			context.TODO(),
			getKey(serverToAdd.ID, serverToAdd.Type),
			serverToAdd.AsJSONString(),
		)
		assert.NoError(t, err)
	}

	parallelGetter := newParallelGetter(cli, 5)
	for _, serverToAdd := range serversToAdd {
		payload := []byte("{\"id\":\"" + serverToAdd.ID + "\",\"type\":\"" + serverToAdd.Type + "\",\"frontend\":true,\"hostname\":\"" + serverToAdd.ID + "\",\"metadata\":{\"region\":\"us\"}}")
		parallelGetter.addWorkWithPayload(serverToAdd.Type, serverToAdd.ID, payload)
	}

	servers := parallelGetter.waitAndGetResult()
	assert.Equal(t, len(serversToAdd), len(servers))

	// We add the returned servers to a map first, since the results may be out the order they were added.
	serversMap := map[string]*Server{}
	for _, sv := range servers {
		_, ok := serversMap[sv.ID]
		assert.False(t, ok)
		serversMap[sv.ID] = sv
	}

	for _, serverToAdd := range serversToAdd {
		sv, ok := serversMap[serverToAdd.ID]
		assert.True(t, ok)
		assert.Equal(t, serverToAdd.Type, sv.Type)
		assert.Equal(t, serverToAdd.ID, sv.ID)
		assert.Equal(t, serverToAdd.Frontend, sv.Frontend)
	}
}

func TestEtcdWatcherCompactionErrorHandling(t *testing.T) {
	t.Parallel()

	config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
	config.SyncServers.Interval = 100 * time.Millisecond
	c, cli := helpers.GetTestEtcd(t)
	defer c.Terminate(t)

	server := NewServer("test-server", "test-type", false, nil)
	e := getEtcdSD(t, config, server, cli)
	e.Init()

	assert.NotNil(t, rpctypes.ErrCompacted)
	assert.NotNil(t, rpctypes.ErrFutureRev)
}

// The SetServing tests are not parallel: the etcd integration helper skips a
// test when other paused parallel tests look like leaked goroutines. They shut
// every service discovery down so its goroutines don't fail the leak check.

func TestEtcdSDSetServing(t *testing.T) {
	for _, table := range etcdSDTables {
		t.Run(table.server.ID, func(t *testing.T) {
			config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
			c, cli := helpers.GetTestEtcd(t)
			defer c.Terminate(t)
			e := getEtcdSD(t, config, table.server, cli)
			assert.NoError(t, e.Init())
			defer e.Shutdown()
			key := getKey(table.server.ID, table.server.Type)
			assert.True(t, e.IsServing())

			err := e.SetServing(context.TODO(), false)
			assert.NoError(t, err)
			assert.False(t, e.IsServing())
			v, err := cli.Get(context.TODO(), key)
			assert.NoError(t, err)
			assert.Equal(t, 0, len(v.Kvs))
			// the lease stays alive, so the server can rejoin with it
			ttl, err := cli.TimeToLive(context.TODO(), e.leaseID)
			assert.NoError(t, err)
			assert.Greater(t, ttl.TTL, int64(0))

			err = e.SetServing(context.TODO(), true)
			assert.NoError(t, err)
			assert.True(t, e.IsServing())
			v, err = cli.Get(context.TODO(), key)
			assert.NoError(t, err)
			assert.Equal(t, 1, len(v.Kvs))
			assert.Equal(t, table.server.AsJSONString(), string(v.Kvs[0].Value))
			assert.Equal(t, int64(e.leaseID), v.Kvs[0].Lease)
		})
	}
}

func TestEtcdSDSetServingIsIdempotent(t *testing.T) {
	config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
	c, cli := helpers.GetTestEtcd(t)
	defer c.Terminate(t)
	server := NewServer("backend-1", "type1", false, nil)
	e := getEtcdSD(t, config, server, cli)
	assert.NoError(t, e.Init())
	defer e.Shutdown()

	assert.NoError(t, e.SetServing(context.TODO(), false))
	assert.NoError(t, e.SetServing(context.TODO(), false))
	assert.False(t, e.IsServing())
	assert.NoError(t, e.SetServing(context.TODO(), true))
	assert.NoError(t, e.SetServing(context.TODO(), true))
	assert.True(t, e.IsServing())
	v, err := cli.Get(context.TODO(), getKey(server.ID, server.Type))
	assert.NoError(t, err)
	assert.Equal(t, 1, len(v.Kvs))
}

func TestEtcdSDSetServingWithoutClient(t *testing.T) {
	config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
	server := NewServer("backend-1", "type1", false, nil)
	e := getEtcdSD(t, config, server, nil)
	err := e.SetServing(context.TODO(), false)
	assert.ErrorIs(t, err, constants.ErrServiceDiscoveryNotInitialized)
	assert.True(t, e.IsServing())
}

func TestEtcdSDBootstrapServerWhileNotServing(t *testing.T) {
	config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
	c, cli := helpers.GetTestEtcd(t)
	defer c.Terminate(t)
	server := NewServer("backend-1", "type1", false, nil)
	e := getEtcdSD(t, config, server, cli)
	assert.NoError(t, e.Init())
	defer e.Shutdown()
	assert.NoError(t, e.SetServing(context.TODO(), false))

	// a lease renewal re-bootstraps the server; it must not put it back
	assert.NoError(t, e.grantLease())
	assert.NoError(t, e.bootstrapServer(server))
	v, err := cli.Get(context.TODO(), getKey(server.ID, server.Type))
	assert.NoError(t, err)
	assert.Equal(t, 0, len(v.Kvs))

	// rejoining uses the renewed lease
	assert.NoError(t, e.SetServing(context.TODO(), true))
	v, err = cli.Get(context.TODO(), getKey(server.ID, server.Type))
	assert.NoError(t, err)
	assert.Equal(t, 1, len(v.Kvs))
	assert.Equal(t, int64(e.leaseID), v.Kvs[0].Lease)
}

func TestEtcdSDSetServingSeenByOtherServers(t *testing.T) {
	config := config.NewDefaultPitayaConfig().Cluster.SD.Etcd
	c, _ := helpers.GetTestEtcd(t)
	defer c.Terminate(t)

	// Init namespaces the client it is given, so each server gets its own.
	newSD := func(server *Server) *etcdServiceDiscovery {
		cli, err := c.NewClientV3(0)
		assert.NoError(t, err)
		t.Cleanup(func() { cli.Close() })
		e := getEtcdSD(t, config, server, cli)
		assert.NoError(t, e.Init())
		t.Cleanup(func() { e.Shutdown() })
		return e
	}
	watcher := newSD(NewServer("frontend-1", "connector", true, nil))
	sick := newSD(NewServer("backend-1", "metagame", false, nil))
	newSD(NewServer("backend-2", "metagame", false, nil))

	backendIDs := func() string {
		servers, _ := watcher.GetServersByType("metagame")
		ids := make([]string, 0, len(servers))
		for id := range servers {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		return strings.Join(ids, ",")
	}
	helpers.ShouldEventuallyReturn(t, backendIDs, "backend-1,backend-2")

	assert.NoError(t, sick.SetServing(context.TODO(), false))
	helpers.ShouldEventuallyReturn(t, backendIDs, "backend-2")

	// the server comes back even though the watcher had seen it before
	assert.NoError(t, sick.SetServing(context.TODO(), true))
	helpers.ShouldEventuallyReturn(t, backendIDs, "backend-1,backend-2")
}
