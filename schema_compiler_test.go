package sqlserver

import (
	"context"
	"testing"

	"github.com/gradii/framework/contracts/database/driver"
	"github.com/gradii/framework/database/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSchemaCompilerKeepsOrdinaryAndAdvancedColumns(t *testing.T) {
	blueprint := schema.NewBlueprint(nil, "app_", "items")
	blueprint.Create()
	blueprint.ID().StartingValue(21)
	blueprint.String("name", 40).Collation("Latin1_General_100_CI_AS").Default("hello").Comment("column comment")
	blueprint.Binary("payload", 16).Fixed()
	blueprint.Computed("twice", "[id] * 2").Persisted()
	blueprint.Comment("table comment")
	statements, err := blueprint.CompileStatements(NewGrammar("app_"))
	require.NoError(t, err)
	require.NotEmpty(t, statements)
	assert.Contains(t, statements[0].SQL, "[id] bigint not null identity(21,1) primary key")
	assert.Contains(t, statements[0].SQL, "[name] nvarchar(40) collate Latin1_General_100_CI_AS not null default N'hello'")
	assert.Contains(t, statements[0].SQL, "[payload] binary(16) not null")
	assert.Contains(t, statements[0].SQL, "[twice] as ([id] * 2) persisted")
	comments := 0
	for _, statement := range statements {
		if len(statement.Bindings) == 4 {
			comments++
		}
	}
	assert.Equal(t, 2, comments)
}
func TestSchemaCompilerChangeRemovesDefaultsBeforeAlter(t *testing.T) {
	blueprint := schema.NewBlueprint(nil, "", "items")
	blueprint.String("name", 90).Nullable().Default("new").Change()
	statements, err := blueprint.CompileStatements(NewGrammar(""))
	require.NoError(t, err)
	require.Len(t, statements, 3)
	assert.Contains(t, statements[0].SQL, "quotename(object_name(c.default_object_id))")
	assert.Equal(t, []any{"[items]", "name"}, statements[0].Bindings)
	assert.Equal(t, "alter table [items] alter column [name] nvarchar(90) null", statements[1].SQL)
	assert.Equal(t, "alter table [items] add default N'new' for [name]", statements[2].SQL)
}

func TestSchemaCompilerDateAndYearUseCurrent(t *testing.T) {
	createBp := schema.NewBlueprint(nil, "", "events")
	createBp.Create()
	createBp.Date("event_date").UseCurrent()
	createBp.Year("event_year").UseCurrent()
	statements, err := createBp.CompileStatements(NewGrammar(""))
	require.NoError(t, err)
	require.Equal(t, []driver.SchemaStatement{
		{SQL: "create table [events] ([event_date] date not null default CAST(GETDATE() AS DATE), [event_year] integer not null default CAST(YEAR(GETDATE()) AS INTEGER))"},
	}, statements)

	changeBp := schema.NewBlueprint(nil, "", "events")
	changeBp.Date("event_date").UseCurrent().Change()
	changeBp.Year("event_year").UseCurrent().Change()
	statements, err = changeBp.CompileStatements(NewGrammar(""))
	require.NoError(t, err)
	require.Len(t, statements, 6)
	assert.Equal(t, "alter table [events] alter column [event_date] date not null", statements[1].SQL)
	assert.Equal(t, "alter table [events] alter column [event_year] integer not null", statements[3].SQL)
	assert.Equal(t, "alter table [events] add default CAST(GETDATE() AS DATE) for [event_date]", statements[4].SQL)
	assert.Equal(t, "alter table [events] add default CAST(YEAR(GETDATE()) AS INTEGER) for [event_year]", statements[5].SQL)
}

type currentSchemaTestCatalog struct {
	driver.SchemaCatalog
	rows      []map[string]any
	err       error
	statement driver.SchemaStatement
}

func (c *currentSchemaTestCatalog) Select(statement driver.SchemaStatement) ([]map[string]any, error) {
	c.statement = statement
	return c.rows, c.err
}

func TestResolveCurrentSchemasPrefersLiveSessionSchema(t *testing.T) {
	g := NewGrammar("")

	catalog := &currentSchemaTestCatalog{rows: []map[string]any{{"name": "dbo"}}}
	schemas, err := g.ResolveCurrentSchemas(driver.SchemaConnectionInfo{Schema: "configured_schema"}, catalog)
	require.NoError(t, err)
	require.Equal(t, []string{"dbo"}, schemas)
	require.Equal(t, "select schema_name() as name", catalog.statement.SQL)

	customSession := &currentSchemaTestCatalog{rows: []map[string]any{{"name": "sales"}}}
	schemas, err = g.ResolveCurrentSchemas(driver.SchemaConnectionInfo{Schema: "configured_schema"}, customSession)
	require.NoError(t, err)
	require.Equal(t, []string{"sales"}, schemas)

	_, err = g.ResolveCurrentSchemas(driver.SchemaConnectionInfo{Schema: "configured_schema"}, &currentSchemaTestCatalog{err: context.Canceled})
	require.ErrorIs(t, err, context.Canceled)

	schemas, err = g.ResolveCurrentSchemas(driver.SchemaConnectionInfo{Schema: "configured_schema"}, &currentSchemaTestCatalog{})
	require.NoError(t, err)
	require.Equal(t, []string{"configured_schema"}, schemas)

	schemas, err = g.ResolveCurrentSchemas(driver.SchemaConnectionInfo{}, &currentSchemaTestCatalog{})
	require.NoError(t, err)
	require.Equal(t, []string{"dbo"}, schemas)

	schemas, err = g.ResolveCurrentSchemas(driver.SchemaConnectionInfo{Schema: "configured_schema"}, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"configured_schema"}, schemas)

	schemas, err = g.ResolveCurrentSchemas(driver.SchemaConnectionInfo{}, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"dbo"}, schemas)
}
