package sqlserver

import (
	"testing"
	"time"

	"github.com/gradii/framework/contracts/database"
	"github.com/gradii/framework/errors"
	"github.com/gradii/sqlserver/contracts"
	drivererrors "github.com/gradii/sqlserver/errors"
	"github.com/microsoft/go-mssqldb/msdsn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConnectorDSNPreservesValuesAndNativeOptions(t *testing.T) {
	endpoint := database.Config{Host: "::1", Port: 1433, Database: "app db", Username: "user:@x", Password: "p/@?#%word", Charset: "utf8", Timezone: "Asia/Shanghai"}
	connectionString, err := connectorDSN(endpoint)
	require.NoError(t, err)
	parsed, err := msdsn.Parse(connectionString)
	require.NoError(t, err)
	assert.Equal(t, endpoint.Username, parsed.User)
	assert.Equal(t, endpoint.Password, parsed.Password)
	assert.Equal(t, endpoint.Database, parsed.Database)
	assert.Equal(t, "Asia/Shanghai", parsed.Encoding.GetTimezone().String())
	assert.Equal(t, "true", parsed.Parameters["multipleactiveresultsets"])
	assert.Equal(t, "utf8", parsed.Parameters["charset"])
	connector, err := NewConnector(endpoint)
	require.NoError(t, err)
	require.NotNil(t, connector)
	explicit := "sqlserver://custom:secret@127.0.0.1:1433?database=other&encrypt=disable&timezone=UTC&MultipleActiveResultSets=false"
	endpoint.Dsn = explicit
	connectionString, err = connectorDSN(endpoint)
	require.NoError(t, err)
	assert.Equal(t, explicit, connectionString)
	parsed, err = msdsn.Parse(connectionString)
	require.NoError(t, err)
	assert.Equal(t, time.UTC, parsed.Encoding.GetTimezone())
	assert.Equal(t, "false", parsed.Parameters["multipleactiveresultsets"])
}

func TestConnectorRejectsInvalidSettingsWithoutConnecting(t *testing.T) {
	_, err := NewConnector(database.Config{})
	assert.ErrorIs(t, err, errors.DatabaseConfigNotFound)
	_, err = NewConnector(database.Config{Host: "localhost", Port: 70000})
	assert.ErrorIs(t, err, drivererrors.InvalidPort)
	_, err = NewConnector(database.Config{Host: "localhost", Timezone: "missing/timezone"})
	require.Error(t, err)
	_, err = NewConnector(database.Config{Dsn: "sqlserver://localhost?timezone=missing/timezone"})
	require.Error(t, err)
}

func TestConnectorPriorityAndPoolSchemaPropagation(t *testing.T) {
	custom := &stubConnector{name: "custom"}
	connector, err := NewConnector(database.Config{
		Connector: custom,
		Dsn:       "sqlserver://localhost?timezone=missing/timezone",
		Port:      70000,
	})
	require.NoError(t, err)
	require.Same(t, custom, connector)

	defaultConnector := &stubConnector{name: "connection-default"}
	readerOverride := &stubConnector{name: "reader-override"}

	driverInstance := NewSqlserver(configValues{values: map[string]any{
		"database.connections.mssql.connector": defaultConnector,
		"database.connections.mssql.dsn":       "sqlserver://localhost?timezone=missing/timezone",
		"database.connections.mssql.schema":    "billing",
		"database.connections.mssql.prefix":    "ms_",
		"database.connections.mssql.read": []contracts.Config{
			{Host: "reader1.local"},
			{Connector: readerOverride, Schema: "analytics", Host: "reader2.local"},
		},
	}}, nil, nil, "mssql")

	pool := driverInstance.Pool()
	require.Len(t, pool.Writers, 1)
	require.Same(t, defaultConnector, pool.Writers[0].Connector)
	require.Equal(t, "billing", pool.Writers[0].Schema)
	require.Equal(t, "ms_", pool.Writers[0].Prefix)

	writerConn, err := driverInstance.Dialect().NewConnector(pool.Writers[0])
	require.NoError(t, err)
	require.Same(t, defaultConnector, writerConn)

	require.Len(t, pool.Readers, 2)
	require.Same(t, defaultConnector, pool.Readers[0].Connector)
	require.Equal(t, "billing", pool.Readers[0].Schema)
	require.Same(t, readerOverride, pool.Readers[1].Connector)
	require.Equal(t, "analytics", pool.Readers[1].Schema)

	readerConn, err := driverInstance.Dialect().NewConnector(pool.Readers[1])
	require.NoError(t, err)
	require.Same(t, readerOverride, readerConn)
}
