package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"carsharing/internal/config"
	"carsharing/internal/database"
	"carsharing/internal/services"
	"carsharing/internal/web"
)

func main() {
	migrateOnly := flag.Bool(
		"migrate",
		false,
		"выполнить миграции базы данных и завершить работу",
	)

	createAdmin := flag.Bool(
		"create-admin",
		false,
		"создать первоначального администратора приложения",
	)

	flag.Parse()

	if *migrateOnly && *createAdmin {
		log.Fatal(
			"Режимы migrate и create-admin несовместимы",
		)
	}

	cfg := config.Load()

	db, err := database.Connect(cfg)
	if err != nil {
		log.Fatal(err)
	}

	log.Println("Подключение к PostgreSQL установлено")

	sqlDB, err := db.DB()
	if err != nil {
		log.Fatal(err)
	}
	defer sqlDB.Close()

	var actualDBUser string

	if err := db.Raw(
		"SELECT current_user",
	).Scan(&actualDBUser).Error; err != nil {
		log.Fatal(
			"Не удалось определить роль PostgreSQL",
		)
	}

	if *migrateOnly &&
		actualDBUser == config.RuntimeDBUser {
		log.Fatal(
			"Миграции требуют отдельной административной роли PostgreSQL",
		)
	}

	if !*migrateOnly &&
		actualDBUser != config.RuntimeDBUser {
		log.Fatal(
			"Обычный запуск требует ограниченной роли PostgreSQL",
		)
	}

	if !*migrateOnly {
		var safeRole bool

		err := db.Raw(`
			SELECT NOT (
				rolsuper OR
				rolcreatedb OR
				rolcreaterole OR
				rolreplication OR
				rolbypassrls
			)
			AND NOT has_database_privilege(
				current_user,
				current_database(),
				'CREATE'
			)
			AND NOT has_schema_privilege(
				current_user,
				'public',
				'CREATE'
			)
			FROM pg_roles
			WHERE rolname = current_user
		`).Scan(&safeRole).Error

		if err != nil || !safeRole {
			log.Fatal(
				"Роль PostgreSQL имеет недопустимые полномочия",
			)
		}

		log.Println(
			"Подключение выполнено от ограниченной роли PostgreSQL",
		)

		log.Println(
			"Миграции отключены в обычном режиме запуска",
		)

		svc := services.New(db)

		if *createAdmin {
			fullName := os.Getenv("ADMIN_FULL_NAME")
			email := os.Getenv("ADMIN_EMAIL")
			password := os.Getenv("ADMIN_PASSWORD")

			if fullName == "" ||
				email == "" ||
				password == "" {
				log.Fatal(
					"Для создания администратора задайте " +
						"ADMIN_FULL_NAME, ADMIN_EMAIL и ADMIN_PASSWORD",
				)
			}

			ctx, cancel := context.WithTimeout(
				context.Background(),
				15*time.Second,
			)

			err := svc.Auth.EnsureAdmin(
				ctx,
				fullName,
				email,
				password,
			)

			cancel()

			if err != nil {
				log.Fatal(
					"Не удалось создать первоначального администратора",
				)
			}

			log.Println(
				"Первоначальный администратор создан " +
					"или уже существует",
			)

			return
		}

		server := web.New(svc)

		ctx, stop := signal.NotifyContext(
			context.Background(),
			os.Interrupt,
			syscall.SIGTERM,
		)
		defer stop()

		log.Println(
			"Инициализация CarSharing завершена",
		)

		if err := server.Run(
			ctx,
			cfg.ServerPort,
		); err != nil {
			log.Fatalf(
				"Ошибка HTTP-сервера: %v",
				err,
			)
		}

		return
	}

	if err := database.Migrate(db); err != nil {
		log.Fatalf(
			"Ошибка обновления базы данных: %v",
			err,
		)
	}

	log.Println("Структура базы данных обновлена")
	log.Println("Демонстрационные данные подготовлены")
	log.Println("Инициализация CarSharing завершена")
}
