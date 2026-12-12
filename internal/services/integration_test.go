package services

import (
	"context"
	"errors"
	"math"
	"math/big"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"carsharing/internal/database"
	"carsharing/internal/models"
	"carsharing/internal/repositories"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func integrationMust(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func integrationAssert(
	t *testing.T,
	condition bool,
	message string,
) {
	t.Helper()

	if !condition {
		t.Fatal(message)
	}
}

func integrationExpect(
	t *testing.T,
	got error,
	want error,
) {
	t.Helper()

	if !errors.Is(got, want) {
		t.Fatalf(
			"expected error %v, got %v",
			want, got,
		)
	}
}

// openIntegrationDB разрешает работу только
// со специально созданной пустой тестовой БД.
func openIntegrationDB(t *testing.T) *gorm.DB {
	t.Helper()

	dsn := os.Getenv("CARSHARING_TEST_DSN")

	if dsn == "" {
		t.Skip(
			"CARSHARING_TEST_DSN is not configured",
		)
	}

	parsed, err := url.Parse(dsn)
	integrationMust(t, err)

	namePattern := regexp.MustCompile(
		`^/carsharing_test_[0-9]{8}_[0-9]{6}_[0-9]+$`,
	)

	if parsed.Scheme != "postgres" ||
		parsed.Hostname() != "localhost" ||
		parsed.Port() != "5432" ||
		!namePattern.MatchString(parsed.Path) ||
		parsed.RawQuery != "sslmode=disable" ||
		parsed.Fragment != "" {
		t.Fatal(
			"refusing unsafe integration database DSN",
		)
	}

	expectedDB := strings.TrimPrefix(
		parsed.Path, "/",
	)

	db, err := gorm.Open(
		postgres.Open(dsn),
		&gorm.Config{
			Logger: logger.Default.LogMode(
				logger.Silent,
			),
		},
	)
	if err != nil {
		t.Fatal(
			"cannot connect to integration database",
		)
	}

	sqlDB, err := db.DB()
	integrationMust(t, err)

	sqlDB.SetMaxOpenConns(8)
	sqlDB.SetMaxIdleConns(4)

	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	var actualDB string

	integrationMust(
		t,
		db.WithContext(ctx).
			Raw("SELECT current_database()").
			Scan(&actualDB).Error,
	)

	integrationAssert(
		t,
		actualDB == expectedDB &&
			actualDB != "carsharing",
		"unexpected database name",
	)

	var existingObjects int64

	integrationMust(
		t,
		db.WithContext(ctx).Raw(`
			SELECT COUNT(*)
			FROM pg_class
			WHERE relnamespace =
				'public'::regnamespace
			  AND relkind IN (
				'r', 'p', 'v', 'm', 'f', 'S'
			  )
		`).Scan(&existingObjects).Error,
	)

	integrationAssert(
		t,
		existingObjects == 0,
		"integration database must be empty",
	)

	return db
}

type rentalAttempt struct {
	actorID uint
	rental  *models.Rental
	err     error
}

// raceStarts запускает две попытки аренды
// через общий стартовый сигнал.
func raceStarts(
	ctx context.Context,
	service *RentalService,
	firstUser uint,
	firstCar uint,
	secondUser uint,
	secondCar uint,
) (rentalAttempt, rentalAttempt) {
	start := make(chan struct{})
	results := make(chan rentalAttempt, 2)

	run := func(userID, carID uint) {
		<-start

		rental, err := service.Start(
			ctx, userID, carID,
		)

		results <- rentalAttempt{
			actorID: userID,
			rental:  rental,
			err:     err,
		}
	}

	go run(firstUser, firstCar)
	go run(secondUser, secondCar)

	close(start)

	return <-results, <-results
}

func checkRaceWinner(
	t *testing.T,
	first rentalAttempt,
	second rentalAttempt,
	expectedError error,
) rentalAttempt {
	t.Helper()

	if first.err != nil && second.err != nil {
		t.Fatalf(
			"both rental attempts failed: %v; %v",
			first.err, second.err,
		)
	}

	if first.err == nil && second.err == nil {
		t.Fatal(
			"both competing rental attempts succeeded",
		)
	}

	if first.err == nil {
		integrationExpect(
			t, second.err, expectedError,
		)

		integrationAssert(
			t,
			first.rental != nil,
			"missing rental result",
		)

		return first
	}

	integrationExpect(
		t, first.err, expectedError,
	)

	integrationAssert(
		t,
		second.rental != nil,
		"missing rental result",
	)

	return second
}

func TestBackendIntegration(t *testing.T) {
	db := openIntegrationDB(t)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Minute,
	)
	defer cancel()

	// 1. Миграции с нуля и повторный запуск.
	t.Log("migration and seed")

	integrationMust(t, database.Migrate(
		db.WithContext(ctx),
	))

	integrationMust(t, database.Migrate(
		db.WithContext(ctx),
	))

	runtimeDB := openRuntimeIntegrationDB(
		t, ctx, db,
	)

	repos := repositories.New(runtimeDB)
	s := New(runtimeDB)

	carsCount, err := repos.Cars.Count(ctx)
	integrationMust(t, err)

	integrationAssert(
		t,
		carsCount == 8,
		"expected eight demo cars",
	)

	tariffs, err := repos.Tariffs.List(
		ctx, repositories.TariffFilter{},
	)
	integrationMust(t, err)

	zones, err := repos.Zones.List(
		ctx, repositories.ZoneFilter{},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		len(tariffs) == 8 && len(zones) == 3,
		"unexpected seed reference counts",
	)

	// 2. Регистрация и создание администратора.
	t.Log("registration and administrator")

	const oldPassword = "TestPassword123!"
	const newPassword = "NewPassword456!"
	const adminPassword = "TestAdmin789!"

	alice, err := s.Auth.Register(
		ctx,
		RegistrationInput{
			FullName: "Тестовый клиент А",
			Email:    "  ALICE@example.test  ",
			Password: oldPassword,
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		alice.Role == models.RoleUser &&
			alice.Email == "alice@example.test" &&
			alice.PasswordHash == "",
		"registration result is invalid",
	)

	bob, err := s.Auth.Register(
		ctx,
		RegistrationInput{
			FullName: "Тестовый клиент Б",
			Email:    "bob@example.test",
			Password: oldPassword,
		},
	)
	integrationMust(t, err)

	_, err = s.Auth.Register(
		ctx,
		RegistrationInput{
			FullName: "Дубликат",
			Email:    "ALICE@example.test",
			Password: oldPassword,
		},
	)

	var validation *ValidationError

	integrationAssert(
		t,
		errors.As(err, &validation) &&
			validation.Fields["email"] != "",
		"duplicate email must be rejected",
	)

	integrationMust(
		t,
		s.Auth.EnsureAdmin(
			ctx,
			"Тестовый администратор",
			"admin@example.test",
			adminPassword,
		),
	)

	integrationMust(
		t,
		s.Auth.EnsureAdmin(
			ctx,
			"Тестовый администратор",
			"admin@example.test",
			adminPassword,
		),
	)

	admin, err := repos.Users.FindByEmail(
		ctx, "admin@example.test",
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		admin.Role == models.RoleAdmin,
		"administrator role missing",
	)

	integrationExpect(
		t,
		s.Auth.EnsureAdmin(
			ctx,
			"Тестовый клиент А",
			alice.Email,
			adminPassword,
		),
		ErrForbidden,
	)

	storedAlice, err := repos.Users.FindByID(
		ctx, alice.ID,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		storedAlice.PasswordHash != oldPassword &&
			storedAlice.PasswordHash != "",
		"password is not stored as a hash",
	)

	// 3. Авторизация и отзыв сессий.
	t.Log("authentication and session lifecycle")

	_, err = s.Auth.Login(
		ctx, alice.Email, "incorrect",
	)
	integrationExpect(
		t, err, ErrInvalidCredentials,
	)

	_, err = s.Auth.Login(
		ctx, "unknown@example.test", oldPassword,
	)
	integrationExpect(
		t, err, ErrInvalidCredentials,
	)

	loginAlice, err := s.Auth.Login(
		ctx, alice.Email, oldPassword,
	)
	integrationMust(t, err)

	session, err := s.Auth.Authenticate(
		ctx, loginAlice.Token,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		session.UserID == alice.ID &&
			session.User.Role == models.RoleUser &&
			session.TokenHash ==
				hashToken(loginAlice.Token) &&
			session.CSRFToken ==
				loginAlice.CSRFToken,
		"session data is inconsistent",
	)

	integrationMust(
		t,
		s.Auth.Logout(ctx, loginAlice.Token),
	)

	_, err = s.Auth.Authenticate(
		ctx, loginAlice.Token,
	)
	integrationExpect(t, err, ErrUnauthorized)

	loginAlice, err = s.Auth.Login(
		ctx, alice.Email, oldPassword,
	)
	integrationMust(t, err)

	// 4. Профиль и изменение пароля.
	t.Log("profile and password")

	integrationMust(
		t,
		s.Users.UpdateProfile(
			ctx,
			alice.ID,
			ProfileInput{
				FullName: "Обновлённый клиент",
				Email:    alice.Email,
			},
		),
	)

	profile, err := s.Users.Profile(
		ctx, alice.ID,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		profile.FullName == "Обновлённый клиент" &&
			profile.PasswordHash == "",
		"profile update failed",
	)

	integrationMust(
		t,
		s.Users.ChangePassword(
			ctx,
			alice.ID,
			PasswordInput{
				CurrentPassword: oldPassword,
				NewPassword:     newPassword,
			},
		),
	)

	_, err = s.Auth.Authenticate(
		ctx, loginAlice.Token,
	)
	integrationExpect(t, err, ErrUnauthorized)

	_, err = s.Auth.Login(
		ctx, alice.Email, oldPassword,
	)
	integrationExpect(
		t, err, ErrInvalidCredentials,
	)

	_, err = s.Auth.Login(
		ctx, alice.Email, newPassword,
	)
	integrationMust(t, err)

	// 5. Управление ролями.
	t.Log("role authorization")

	_, err = s.Users.List(
		ctx,
		alice.ID,
		repositories.UserFilter{},
	)
	integrationExpect(t, err, ErrForbidden)

	integrationExpect(
		t,
		s.Users.ChangeRole(
			ctx,
			admin.ID,
			admin.ID,
			models.RoleUser,
		),
		ErrForbidden,
	)

	loginBob, err := s.Auth.Login(
		ctx, bob.Email, oldPassword,
	)
	integrationMust(t, err)

	integrationMust(
		t,
		s.Users.ChangeRole(
			ctx,
			admin.ID,
			bob.ID,
			models.RoleAdmin,
		),
	)

	_, err = s.Auth.Authenticate(
		ctx, loginBob.Token,
	)
	integrationExpect(t, err, ErrUnauthorized)

	users, err := s.Users.List(
		ctx,
		bob.ID,
		repositories.UserFilter{},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		len(users) == 3,
		"unexpected users count",
	)

	integrationMust(
		t,
		s.Users.ChangeRole(
			ctx,
			admin.ID,
			bob.ID,
			models.RoleUser,
		),
	)

	// 6. CRUD справочников.
	t.Log("catalog CRUD")

	tariff, err := s.Tariffs.Create(
		ctx,
		admin.ID,
		models.Tariff{
			Name:           "Интеграционный тариф",
			PricePerMinute: 1234,
		},
	)
	integrationMust(t, err)

	zone, err := s.Zones.Create(
		ctx,
		admin.ID,
		models.Zone{
			Name: "Интеграционная зона",
		},
	)
	integrationMust(t, err)

	integrationMust(
		t,
		s.Zones.Update(
			ctx,
			admin.ID,
			zone.ID,
			models.Zone{
				Name:        zone.Name,
				Description: "Тестовое описание",
			},
		),
	)

	updatedZone, err := s.Zones.Get(
		ctx, alice.ID, zone.ID,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		updatedZone.Description ==
			"Тестовое описание",
		"zone update failed",
	)

	unusedTariff, err := s.Tariffs.Create(
		ctx,
		admin.ID,
		models.Tariff{
			Name:           "Неиспользуемый тариф",
			PricePerMinute: 1000,
		},
	)
	integrationMust(t, err)

	integrationMust(
		t,
		s.Tariffs.Delete(
			ctx, admin.ID, unusedTariff.ID,
		),
	)

	unusedZone, err := s.Zones.Create(
		ctx,
		admin.ID,
		models.Zone{
			Name: "Неиспользуемая зона",
		},
	)
	integrationMust(t, err)

	integrationMust(
		t,
		s.Zones.Delete(
			ctx, admin.ID, unusedZone.ID,
		),
	)

	// 7. CRUD автомобилей и проверка фильтров.
	t.Log("car CRUD and search")

	carInput := models.Car{
		Brand:       "Test",
		Model:       "Integration",
		PlateNumber: "IT-ROLLBACK",
		Year:        2024,
		TariffID:    tariff.ID,
		ZoneID:      zone.ID,
		Status:      models.CarAvailable,
	}

	_, err = s.Cars.Create(
		ctx, alice.ID, carInput,
	)
	integrationExpect(t, err, ErrForbidden)

	car, err := s.Cars.Create(
		ctx, admin.ID, carInput,
	)
	integrationMust(t, err)

	_, err = s.Cars.Create(
		ctx, admin.ID, carInput,
	)
	integrationAssert(
		t,
		errors.As(err, &validation),
		"duplicate car must be rejected",
	)

	manualRental := carInput
	manualRental.Status = models.CarRented

	err = s.Cars.Update(
		ctx, admin.ID, car.ID, manualRental,
	)
	integrationAssert(
		t,
		errors.As(err, &validation),
		"manual rented status must be rejected",
	)

	maintenance := carInput
	maintenance.Status = models.CarMaintenance

	integrationMust(
		t,
		s.Cars.Update(
			ctx,
			admin.ID,
			car.ID,
			maintenance,
		),
	)

	_, err = s.Rentals.Start(
		ctx, alice.ID, car.ID,
	)
	integrationExpect(
		t, err, ErrCarUnavailable,
	)

	integrationMust(
		t,
		s.Cars.Update(
			ctx, admin.ID, car.ID, carInput,
		),
	)

	minPrice := int64(1200)
	maxPrice := int64(1300)

	found, err := s.Cars.List(
		ctx,
		alice.ID,
		repositories.CarFilter{
			Query:     "IT-ROLLBACK",
			ZoneID:    zone.ID,
			TariffID:  tariff.ID,
			MinPrice:  &minPrice,
			MaxPrice:  &maxPrice,
			Sort:      "price",
			Direction: "asc",
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		len(found) == 1 && found[0].ID == car.ID,
		"combined car filters failed",
	)

	found, err = s.Cars.List(
		ctx,
		alice.ID,
		repositories.CarFilter{
			Query: "' OR 1=1 --",
			Sort:  "id; SELECT 1",
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		len(found) == 0,
		"unexpected search result",
	)

	integrationExpect(
		t,
		s.Tariffs.Delete(
			ctx, admin.ID, tariff.ID,
		),
		repositories.ErrReferenced,
	)

	integrationExpect(
		t,
		s.Zones.Delete(
			ctx, admin.ID, zone.ID,
		),
		repositories.ErrReferenced,
	)

	disposable := carInput
	disposable.PlateNumber = "IT-DISPOSABLE"

	extraCar, err := s.Cars.Create(
		ctx, admin.ID, disposable,
	)
	integrationMust(t, err)

	integrationMust(
		t,
		s.Cars.Delete(
			ctx, admin.ID, extraCar.ID,
		),
	)

	// 8. Два клиента конкурируют за автомобиль.
	t.Log("two users competing for one car")

	first, second := raceStarts(
		ctx,
		s.Rentals,
		alice.ID,
		car.ID,
		bob.ID,
		car.ID,
	)

	winner := checkRaceWinner(
		t,
		first,
		second,
		ErrCarUnavailable,
	)

	otherID := alice.ID

	if winner.actorID == alice.ID {
		otherID = bob.ID
	}

	_, err = s.Rentals.Finish(
		ctx, otherID, winner.rental.ID,
	)
	integrationExpect(
		t, err, repositories.ErrNotFound,
	)

	_, err = s.Rentals.Get(
		ctx, otherID, winner.rental.ID,
	)
	integrationExpect(
		t, err, repositories.ErrNotFound,
	)

	_, err = s.Rentals.Start(
		ctx, winner.actorID, 1,
	)
	integrationExpect(t, err, ErrActiveRental)

	integrationExpect(
		t,
		s.Users.ChangeRole(
			ctx,
			admin.ID,
			winner.actorID,
			models.RoleAdmin,
		),
		ErrActiveRental,
	)

	integrationExpect(
		t,
		s.Cars.Update(
			ctx, admin.ID, car.ID, carInput,
		),
		ErrInvalidState,
	)

	// 9. Изменение тарифа во время аренды.
	t.Log("historical rental price")

	integrationMust(
		t,
		s.Tariffs.Update(
			ctx,
			admin.ID,
			tariff.ID,
			models.Tariff{
				Name:           tariff.Name,
				PricePerMinute: 9999,
			},
		),
	)

	finished, err := s.Rentals.Finish(
		ctx,
		winner.actorID,
		winner.rental.ID,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		finished.EndedAt != nil &&
			finished.PricePerMinute == 1234,
		"historical price was not preserved",
	)

	_, expectedCost, err := CalculateRentalCost(
		finished.StartedAt,
		*finished.EndedAt,
		1234,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		finished.TotalCost == expectedCost,
		"incorrect final rental cost",
	)

	_, err = s.Rentals.Finish(
		ctx, winner.actorID, finished.ID,
	)
	integrationExpect(
		t, err, ErrRentalCompleted,
	)

	currentCar, err := s.Cars.Get(
		ctx, alice.ID, car.ID,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		currentCar.Status == models.CarAvailable,
		"finished rental did not release car",
	)

	integrationExpect(
		t,
		s.Cars.Delete(
			ctx, admin.ID, car.ID,
		),
		repositories.ErrReferenced,
	)

	history, err := s.Rentals.List(
		ctx,
		otherID,
		repositories.RentalFilter{
			UserID: winner.actorID,
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		len(history) == 0,
		"client history leaked another user's rental",
	)

	_, err = s.Rentals.Get(
		ctx, admin.ID, finished.ID,
	)
	integrationMust(t, err)

	// 10. Один клиент конкурирует за две машины.
	t.Log("one user competing for two cars")

	first, second = raceStarts(
		ctx,
		s.Rentals,
		alice.ID,
		1,
		alice.ID,
		2,
	)

	winner = checkRaceWinner(
		t,
		first,
		second,
		ErrActiveRental,
	)

	_, err = s.Rentals.Finish(
		ctx, alice.ID, winner.rental.ID,
	)
	integrationMust(t, err)

	// 11. Конкурентное удаление тарифа и аренда.
	t.Log("tariff delete versus rental start")

	start := make(chan struct{})
	deleteResult := make(chan error, 1)
	rentalResult := make(chan rentalAttempt, 1)

	go func() {
		<-start

		deleteResult <- s.Tariffs.Delete(
			ctx, admin.ID, tariff.ID,
		)
	}()

	go func() {
		<-start

		rental, err := s.Rentals.Start(
			ctx, bob.ID, car.ID,
		)

		rentalResult <- rentalAttempt{
			actorID: bob.ID,
			rental:  rental,
			err:     err,
		}
	}()

	close(start)

	deletionErr := <-deleteResult
	attempt := <-rentalResult

	integrationExpect(
		t,
		deletionErr,
		repositories.ErrReferenced,
	)

	integrationMust(t, attempt.err)

	integrationAssert(
		t,
		attempt.rental != nil &&
			attempt.rental.PricePerMinute == 9999,
		"new tariff price was not applied",
	)

	_, err = s.Rentals.Finish(
		ctx, bob.ID, attempt.rental.ID,
	)
	integrationMust(t, err)

	// 12. Принудительная ошибка и откат транзакций.
	// Триггер создаётся исключительно в тестовой БД.
	t.Log("transaction rollback")

	integrationMust(
		t,
		db.WithContext(ctx).Exec(`
			CREATE FUNCTION integration_reject_status()
			RETURNS trigger
			LANGUAGE plpgsql
			AS $$
			BEGIN
				IF NEW.plate_number = 'IT-ROLLBACK'
				   AND NEW.status IS DISTINCT
				       FROM OLD.status THEN
					RAISE EXCEPTION
						'integration forced rollback';
				END IF;
				RETURN NEW;
			END;
			$$
		`).Error,
	)

	enableTrigger := func() {
		integrationMust(
			t,
			db.WithContext(ctx).Exec(`
				CREATE TRIGGER integration_reject_status
				BEFORE UPDATE OF status ON cars
				FOR EACH ROW
				EXECUTE FUNCTION
					integration_reject_status()
			`).Error,
		)
	}

	disableTrigger := func() {
		integrationMust(
			t,
			db.WithContext(ctx).Exec(`
				DROP TRIGGER integration_reject_status
				ON cars
			`).Error,
		)
	}

	beforeCount, err := repos.Rentals.Count(ctx)
	integrationMust(t, err)

	enableTrigger()

	_, err = s.Rentals.Start(
		ctx, alice.ID, car.ID,
	)

	integrationAssert(
		t,
		err != nil &&
			strings.Contains(
				err.Error(),
				"integration forced rollback",
			),
		"expected forced start failure",
	)

	afterCount, err := repos.Rentals.Count(ctx)
	integrationMust(t, err)

	integrationAssert(
		t,
		afterCount == beforeCount,
		"failed start left a rental record",
	)

	active, err := s.Rentals.Active(
		ctx, alice.ID,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		active == nil,
		"failed start left active rental",
	)

	currentCar, err = s.Cars.Get(
		ctx, alice.ID, car.ID,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		currentCar.Status == models.CarAvailable,
		"failed start changed car status",
	)

	disableTrigger()

	rollbackRental, err := s.Rentals.Start(
		ctx, alice.ID, car.ID,
	)
	integrationMust(t, err)

	enableTrigger()

	_, err = s.Rentals.Finish(
		ctx, alice.ID, rollbackRental.ID,
	)

	integrationAssert(
		t,
		err != nil &&
			strings.Contains(
				err.Error(),
				"integration forced rollback",
			),
		"expected forced finish failure",
	)

	persisted, err := s.Rentals.Get(
		ctx, alice.ID, rollbackRental.ID,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		persisted.EndedAt == nil &&
			persisted.TotalCost == 0,
		"failed finish changed rental data",
	)

	currentCar, err = s.Cars.Get(
		ctx, alice.ID, car.ID,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		currentCar.Status == models.CarRented,
		"failed finish released the car",
	)

	disableTrigger()

	integrationMust(
		t,
		db.WithContext(ctx).Exec(`
			DROP FUNCTION integration_reject_status()
		`).Error,
	)

	_, err = s.Rentals.Finish(
		ctx, alice.ID, rollbackRental.ID,
	)
	integrationMust(t, err)

	// 13. Статистика на заполненной базе.
	t.Log("statistics and financial visibility")

	completed, err := s.Rentals.List(
		ctx,
		admin.ID,
		repositories.RentalFilter{
			Status: "completed",
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		len(completed) == 4,
		"expected four completed rentals",
	)

	var totalCost int64
	var totalDuration float64

	for _, rental := range completed {
		integrationAssert(
			t,
			rental.EndedAt != nil,
			"completed rental has no end date",
		)

		totalCost += rental.TotalCost
		totalDuration += rental.EndedAt.
			Sub(rental.StartedAt).Minutes()
	}

	stats, err := s.Stats.Get(ctx, admin.ID)
	integrationMust(t, err)

	integrationAssert(
		t,
		stats.CanViewRevenue &&
			stats.Summary.TotalUsers == 3 &&
			stats.Summary.TotalCars == 9 &&
			stats.Summary.AvailableCars == 8 &&
			stats.Summary.MaintenanceCars == 1 &&
			stats.Summary.RentedCars == 0 &&
			stats.Summary.ActiveRentals == 0 &&
			stats.Summary.TotalRentals == 4 &&
			stats.Summary.CompletedRentals == 4 &&
			stats.Summary.Revenue ==
				strconv.FormatInt(totalCost, 10),
		"unexpected statistics summary",
	)

	expectedAverage := int64(
		math.Round(
			float64(totalCost) /
				float64(len(completed)),
		),
	)

	integrationAssert(
		t,
		stats.Summary.AverageCost ==
			expectedAverage,
		"average cost is incorrect",
	)

	expectedDuration := totalDuration /
		float64(len(completed))

	integrationAssert(
		t,
		math.Abs(
			stats.Summary.AverageDurationMinutes-
				expectedDuration,
		) < 0.000001,
		"average duration is incorrect",
	)

	integrationAssert(
		t,
		len(stats.Monthly) == StatisticsMonths,
		"monthly statistics is incomplete",
	)

	var monthlyTotal int64

	for _, row := range stats.Monthly {
		monthlyTotal += row.RentalCount
	}

	integrationAssert(
		t,
		monthlyTotal == 4,
		"monthly rental count is incorrect",
	)

	integrationAssert(
		t,
		len(stats.Popular) > 0 &&
			stats.Popular[0].CarID == car.ID &&
			stats.Popular[0].RentalCount == 3,
		"popular cars statistics is incorrect",
	)

	clientStats, err := s.Stats.Get(
		ctx, alice.ID,
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		!clientStats.CanViewRevenue &&
			clientStats.Summary.Revenue == "0" &&
			clientStats.Summary.AverageCost == 0 &&
			clientStats.Summary.CompletedRentals == 4,
		"client received restricted financial data",
	)

	// Проверяем пагинацию пяти основных списков.
	t.Log("pagination and filtered counts")

	carPage, err := s.Cars.ListPage(
		ctx,
		alice.ID,
		repositories.CarFilter{
			Sort:      "id",
			Direction: "asc",
			Page: repositories.PageRequest{
				Number: 2,
				Size:   3,
			},
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		carPage.Total == 9 &&
			carPage.TotalPages == 3 &&
			carPage.Number == 2 &&
			len(carPage.Items) == 3 &&
			carPage.Items[0].ID == 4 &&
			carPage.Items[2].ID == 6 &&
			carPage.HasPrevious() &&
			carPage.HasNext(),
		"car pagination is incorrect",
	)

	filteredPage, err := s.Cars.ListPage(
		ctx,
		alice.ID,
		repositories.CarFilter{
			Query: "IT-ROLLBACK",
			Page: repositories.PageRequest{
				Number: 99,
				Size:   1,
			},
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		filteredPage.Total == 1 &&
			filteredPage.Number == 1 &&
			filteredPage.TotalPages == 1 &&
			len(filteredPage.Items) == 1 &&
			filteredPage.Items[0].ID == car.ID,
		"filtered car count is incorrect",
	)

	emptyPage, err := s.Cars.ListPage(
		ctx,
		alice.ID,
		repositories.CarFilter{
			Query: "no-such-integration-car",
			Page: repositories.PageRequest{
				Number: 50,
				Size:   20,
			},
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		emptyPage.Total == 0 &&
			emptyPage.TotalPages == 1 &&
			emptyPage.Number == 1 &&
			len(emptyPage.Items) == 0 &&
			emptyPage.FirstItem() == 0 &&
			emptyPage.LastItem() == 0,
		"empty page is incorrect",
	)

	tariffPage, err := s.Tariffs.ListPage(
		ctx,
		alice.ID,
		repositories.TariffFilter{
			Page: repositories.PageRequest{
				Number: 1,
				Size:   2,
			},
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		tariffPage.Total == 9 &&
			tariffPage.TotalPages == 5 &&
			len(tariffPage.Items) == 2,
		"tariff pagination is incorrect",
	)

	zonePage, err := s.Zones.ListPage(
		ctx,
		alice.ID,
		repositories.ZoneFilter{
			Page: repositories.PageRequest{
				Number: 2,
				Size:   3,
			},
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		zonePage.Total == 4 &&
			zonePage.TotalPages == 2 &&
			len(zonePage.Items) == 1,
		"zone pagination is incorrect",
	)

	userPage, err := s.Users.ListPage(
		ctx,
		admin.ID,
		repositories.UserFilter{
			Page: repositories.PageRequest{
				Number: 2,
				Size:   2,
			},
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		userPage.Total == 3 &&
			userPage.TotalPages == 2 &&
			len(userPage.Items) == 1 &&
			userPage.Items[0].PasswordHash == "",
		"user pagination is incorrect",
	)

	_, err = s.Users.ListPage(
		ctx,
		alice.ID,
		repositories.UserFilter{},
	)
	integrationExpect(t, err, ErrForbidden)

	adminRentalPage, err := s.Rentals.ListPage(
		ctx,
		admin.ID,
		repositories.RentalFilter{
			Status: "completed",
			Page: repositories.PageRequest{
				Number: 2,
				Size:   2,
			},
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		adminRentalPage.Total == 4 &&
			adminRentalPage.TotalPages == 2 &&
			len(adminRentalPage.Items) == 2,
		"administrator rental pagination is incorrect",
	)

	var aliceRentalCount int64

	for _, item := range completed {
		if item.UserID == alice.ID {
			aliceRentalCount++
		}
	}

	clientRentalPage, err := s.Rentals.ListPage(
		ctx,
		alice.ID,
		repositories.RentalFilter{
			UserID: bob.ID,
			Status: "completed",
			Page: repositories.PageRequest{
				Number: 1,
				Size:   1,
			},
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		clientRentalPage.Total == aliceRentalCount &&
			len(clientRentalPage.Items) == 1 &&
			clientRentalPage.Items[0].UserID == alice.ID,
		"client pagination leaked another user's data",
	)

	limitedPage, err := s.Cars.ListPage(
		ctx,
		alice.ID,
		repositories.CarFilter{
			Page: repositories.PageRequest{
				Number: 1,
				Size:   10000,
			},
		},
	)
	integrationMust(t, err)

	integrationAssert(
		t,
		limitedPage.Size == repositories.MaxPageSize &&
			limitedPage.Total == 9 &&
			len(limitedPage.Items) == 9,
		"page size limit was not applied",
	)

	// 14. Проверка переполнения общей выручки.
	// Искусственные предельные значения создаются
	// исключительно в изолированной тестовой БД.
	t.Log("revenue beyond bigint range")

	const maxInt64 int64 = 1<<63 - 1

	integrationMust(
		t,
		db.WithContext(ctx).
			Model(&models.Rental{}).
			Where("ended_at IS NOT NULL").
			Update("total_cost", maxInt64).Error,
	)

	stats, err = s.Stats.Get(ctx, admin.ID)
	integrationMust(t, err)

	expectedRevenue := new(big.Int).Mul(
		big.NewInt(maxInt64),
		big.NewInt(int64(len(completed))),
	).String()

	integrationAssert(
		t,
		stats.Summary.Revenue == expectedRevenue,
		"large revenue was not preserved exactly",
	)

	t.Log("all backend integration scenarios passed")
}
