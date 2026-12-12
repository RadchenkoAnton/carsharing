package services

import (
	"context"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// openRuntimeIntegrationDB выдаёт необходимые права
// только внутри новой изолированной тестовой БД.
// Миграции к моменту вызова уже должны быть выполнены.
func openRuntimeIntegrationDB(
	t *testing.T,
	ctx context.Context,
	owner *gorm.DB,
) *gorm.DB {
	t.Helper()

	dsn := os.Getenv(
		"CARSHARING_TEST_RUNTIME_DSN",
	)

	if dsn == "" {
		t.Log(
			"runtime DSN not configured; using test owner",
		)

		return owner
	}

	parsed, err := url.Parse(dsn)
	integrationMust(t, err)

	namePattern := regexp.MustCompile(
		`^/carsharing_test_[0-9]{8}_[0-9]{6}_[0-9]+$`,
	)

	if parsed.Scheme != "postgres" ||
		parsed.Hostname() != "localhost" ||
		parsed.Port() != "5432" ||
		parsed.User == nil ||
		parsed.User.Username() != "carsharing_app" ||
		!namePattern.MatchString(parsed.Path) ||
		parsed.RawQuery != "sslmode=disable" ||
		parsed.Fragment != "" {
		t.Fatal(
			"refusing unsafe runtime integration DSN",
		)
	}

	expectedDB := strings.TrimPrefix(
		parsed.Path, "/",
	)

	var actualDB string

	integrationMust(
		t,
		owner.WithContext(ctx).
			Raw("SELECT current_database()").
			Scan(&actualDB).Error,
	)

	integrationAssert(
		t,
		actualDB == expectedDB &&
			actualDB != "carsharing",
		"runtime database does not match test owner",
	)

	// Имя базы проверено регулярным выражением.
	// Никакие роли и глобальные параметры не изменяются.
	statements := []string{
		`GRANT CONNECT ON DATABASE "` +
			expectedDB + `" TO carsharing_app`,

		`GRANT USAGE ON SCHEMA public
		 TO carsharing_app`,

		`GRANT SELECT, INSERT, UPDATE
		 ON public.users, public.rentals
		 TO carsharing_app`,

		`GRANT SELECT, INSERT, UPDATE, DELETE
		 ON public.cars, public.tariffs, public.zones
		 TO carsharing_app`,

		`GRANT SELECT, INSERT, DELETE
		 ON public.sessions
		 TO carsharing_app`,

		`GRANT USAGE ON SEQUENCE
		 public.users_id_seq,
		 public.cars_id_seq,
		 public.rentals_id_seq,
		 public.tariffs_id_seq,
		 public.zones_id_seq,
		 public.sessions_id_seq
		 TO carsharing_app`,
	}

	integrationMust(
		t,
		owner.WithContext(ctx).Transaction(
			func(tx *gorm.DB) error {
				for _, statement := range statements {
					if err := tx.Exec(
						statement,
					).Error; err != nil {
						return err
					}
				}

				return nil
			},
		),
	)

	runtime, err := gorm.Open(
		postgres.Open(dsn),
		&gorm.Config{
			Logger: logger.Default.LogMode(
				logger.Silent,
			),
		},
	)

	if err != nil {
		t.Fatal(
			"cannot connect using restricted runtime role",
		)
	}

	sqlDB, err := runtime.DB()
	integrationMust(t, err)

	sqlDB.SetMaxOpenConns(8)
	sqlDB.SetMaxIdleConns(4)

	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})

	var identity struct {
		DatabaseName string
		RoleName     string
		SafeRole     bool
	}

	integrationMust(
		t,
		runtime.WithContext(ctx).Raw(`
			SELECT
				current_database() AS database_name,
				current_user AS role_name,
				NOT (
					rolsuper OR
					rolcreatedb OR
					rolcreaterole OR
					rolreplication OR
					rolbypassrls
				) AS safe_role
			FROM pg_roles
			WHERE rolname = current_user
		`).Scan(&identity).Error,
	)

	integrationAssert(
		t,
		identity.DatabaseName == expectedDB &&
			identity.RoleName == "carsharing_app" &&
			identity.SafeRole,
		"unexpected runtime role or database",
	)

	t.Log(
		"integration services use carsharing_app",
	)

	return runtime
}
