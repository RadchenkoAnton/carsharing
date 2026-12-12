package web

import (
	"errors"
	"net/http"

	"carsharing/internal/models"
	"carsharing/internal/repositories"
	"carsharing/internal/services"
)

var userSortOptions = []sortOption{
	{"id", "Номер пользователя"},
	{"name", "ФИО"},
	{"email", "Электронная почта"},
	{"role", "Роль"},
	{"created_at", "Дата регистрации"},
}

// accountPageData содержит данные личного кабинета
// и административного списка пользователей.
type accountPageData struct {
	catalogPageData

	Profile *models.User
	Users   []models.User

	FullName string
	Email    string

	ProfileFields  map[string]string
	PasswordFields map[string]string

	Updated bool
}

// newAccountData получает общие данные страницы
// из проверенной серверной сессии.
func newAccountData(
	r *http.Request,
) accountPageData {
	return accountPageData{
		catalogPageData: newCatalogData(r),
		ProfileFields:   make(map[string]string),
		PasswordFields:  make(map[string]string),
	}
}

func (s *Server) accountReady() bool {
	return s.services != nil &&
		s.services.Users != nil
}

// loadProfile загружает актуальные сведения
// о текущем пользователе через сервис.
func (s *Server) loadProfile(
	r *http.Request,
	data *accountPageData,
) error {
	profile, err := s.services.Users.Profile(
		r.Context(),
		data.Identity.UserID,
	)
	if err != nil {
		return err
	}

	if profile == nil {
		return services.ErrInvalidState
	}

	// Дополнительная защита HTTP-представления.
	// Сервис также удаляет хеш из результата.
	safeProfile := *profile
	safeProfile.PasswordHash = ""

	data.Profile = &safeProfile

	data.FullName = safeProfile.FullName
	data.Email = safeProfile.Email

	return nil
}

// profilePage отображает личный кабинет.
func (s *Server) profilePage(
	w http.ResponseWriter,
	r *http.Request,
) {
	if !s.accountReady() {
		internalError(w)
		return
	}

	data := newAccountData(r)

	if err := s.loadProfile(r, &data); err != nil {
		catalogError(
			w, r, err, "/",
		)
		return
	}

	data.Updated = r.URL.Query().
		Get("updated") == "1"

	renderAuthPage(
		w, r,
		"profile",
		http.StatusOK,
		data,
	)
}

// updateProfile изменяет только ФИО и email
// текущего авторизованного пользователя.
func (s *Server) updateProfile(
	w http.ResponseWriter,
	r *http.Request,
) {
	if !s.accountReady() {
		internalError(w)
		return
	}

	fullName, nameOK := postField(
		r, "full_name",
	)

	email, emailOK := postField(
		r, "email",
	)

	if !nameOK || !emailOK {
		catalogError(
			w, r,
			errInvalidQuery,
			"/profile",
		)
		return
	}

	identity, _ := identityFromRequest(r)

	err := s.services.Users.UpdateProfile(
		r.Context(),
		identity.UserID,
		services.ProfileInput{
			FullName: fullName,
			Email:    email,
		},
	)

	if err != nil {
		var validation *services.ValidationError

		if errors.As(err, &validation) {
			data := newAccountData(r)

			if loadErr := s.loadProfile(
				r, &data,
			); loadErr != nil {
				catalogError(
					w, r, loadErr, "/",
				)
				return
			}

			data.FullName = fullName
			data.Email = email

			data.ProfileFields = validation.Fields

			renderAuthPage(
				w, r,
				"profile",
				http.StatusUnprocessableEntity,
				data,
			)
			return
		}

		catalogError(
			w, r, err, "/profile",
		)
		return
	}

	http.Redirect(
		w, r,
		"/profile?updated=1",
		http.StatusSeeOther,
	)
}

// passwordForm содержит только данные,
// необходимые для передачи в UserService.
//
// Объект никогда не передаётся в HTML-шаблоны.
type passwordForm struct {
	CurrentPassword string
	NewPassword     string
	Confirmation    string
}

// readPasswordForm принимает единственные
// значения обязательных полей POST-формы.
func readPasswordForm(
	r *http.Request,
) (passwordForm, error) {
	current, currentOK := postField(
		r, "current_password",
	)

	password, passwordOK := postField(
		r, "new_password",
	)

	confirmation, confirmationOK := postField(
		r, "new_password_confirmation",
	)

	if !currentOK ||
		!passwordOK ||
		!confirmationOK {
		return passwordForm{}, errInvalidQuery
	}

	return passwordForm{
		CurrentPassword: current,
		NewPassword:     password,
		Confirmation:    confirmation,
	}, nil
}

// renderPasswordErrors отображает ошибки,
// не сохраняя введённые пароли в представлении.
func (s *Server) renderPasswordErrors(
	w http.ResponseWriter,
	r *http.Request,
	fields map[string]string,
) {
	data := newAccountData(r)

	if err := s.loadProfile(r, &data); err != nil {
		catalogError(w, r, err, "/")
		return
	}

	data.PasswordFields = fields

	renderAuthPage(
		w, r,
		"profile",
		http.StatusUnprocessableEntity,
		data,
	)
}

// changePassword вызывает существующий сервис,
// который меняет пароль и отзывает все сессии.
func (s *Server) changePassword(
	w http.ResponseWriter,
	r *http.Request,
) {
	if !s.accountReady() {
		internalError(w)
		return
	}

	form, err := readPasswordForm(r)
	if err != nil {
		catalogError(
			w, r, err, "/profile",
		)
		return
	}

	if form.NewPassword != form.Confirmation {
		s.renderPasswordErrors(
			w, r,
			map[string]string{
				"new_password_confirmation": "Новые пароли не совпадают",
			},
		)
		return
	}

	identity, _ := identityFromRequest(r)

	err = s.services.Users.ChangePassword(
		r.Context(),
		identity.UserID,
		services.PasswordInput{
			CurrentPassword: form.CurrentPassword,
			NewPassword:     form.NewPassword,
		},
	)

	if err != nil {
		var validation *services.ValidationError

		if errors.As(err, &validation) {
			s.renderPasswordErrors(
				w, r, validation.Fields,
			)
			return
		}

		catalogError(
			w, r, err, "/profile",
		)
		return
	}

	// Все серверные сессии уже отозваны
	// внутри транзакции UserService.
	clearSessionCookie(w, r)
	clearGuestCookie(w, r)

	http.Redirect(
		w, r,
		"/login",
		http.StatusSeeOther,
	)
}

// adminUsersPage отображает список пользователей.
// Доступ разрешён только администраторам.
func (s *Server) adminUsersPage(
	w http.ResponseWriter,
	r *http.Request,
) {
	if !s.accountReady() {
		internalError(w)
		return
	}

	data := newAccountData(r)

	query, page, err := readListQuery(
		r,
		userSortOptions,
		"id",
		"asc",
		"role",
	)
	if err != nil {
		catalogError(
			w, r, err, "/admin/users",
		)
		return
	}

	role := query.Get("role")

	if role != "" &&
		role != models.RoleUser &&
		role != models.RoleAdmin {
		catalogError(
			w, r,
			errInvalidQuery,
			"/admin/users",
		)
		return
	}

	result, err := s.services.Users.ListPage(
		r.Context(),
		data.Identity.UserID,
		repositories.UserFilter{
			Query:     query.Get("q"),
			Role:      role,
			Sort:      query.Get("sort"),
			Direction: query.Get("direction"),
			Page:      page,
		},
	)
	if err != nil {
		catalogError(
			w, r, err, "/admin/users",
		)
		return
	}

	data.Users = result.Items

	// Хеши паролей не должны попадать
	// в данные HTML-представления.
	for i := range data.Users {
		data.Users[i].PasswordHash = ""
	}

	data.SortOptions = userSortOptions

	applyPageInfo(
		&data.catalogPageData,
		"/admin/users",
		query,
		result.PageInfo,
	)

	renderAuthPage(
		w, r,
		"admin-users",
		http.StatusOK,
		data,
	)
}

// adminChangeRole меняет роль другого пользователя.
// Предметные ограничения остаются в UserService.
func (s *Server) adminChangeRole(
	w http.ResponseWriter,
	r *http.Request,
) {
	if !s.accountReady() {
		internalError(w)
		return
	}

	targetID, err := parseOptionalID(
		r.PathValue("id"),
	)

	if err != nil || targetID == 0 {
		catalogError(
			w, r,
			repositories.ErrNotFound,
			"/admin/users",
		)
		return
	}

	role, ok := postField(r, "role")

	if !ok {
		catalogError(
			w, r,
			errInvalidQuery,
			"/admin/users",
		)
		return
	}

	if role != models.RoleUser &&
		role != models.RoleAdmin {
		data := newCatalogData(r)

		data.ErrorMessage =
			"Выберите допустимую роль пользователя"

		data.BackURL = "/admin/users"

		renderAuthPage(
			w, r,
			"app-error",
			http.StatusUnprocessableEntity,
			data,
		)
		return
	}

	identity, _ := identityFromRequest(r)

	if targetID == identity.UserID {
		data := newCatalogData(r)

		data.ErrorMessage =
			"Нельзя изменить собственную роль"

		data.BackURL = "/admin/users"

		renderAuthPage(
			w, r,
			"app-error",
			http.StatusForbidden,
			data,
		)
		return
	}

	err = s.services.Users.ChangeRole(
		r.Context(),
		identity.UserID,
		targetID,
		role,
	)

	if errors.Is(err, services.ErrActiveRental) {
		data := newCatalogData(r)

		data.ErrorMessage =
			"Нельзя изменить роль пользователя, " +
				"пока у него есть активная аренда"

		data.BackURL = "/admin/users"

		renderAuthPage(
			w, r,
			"app-error",
			http.StatusConflict,
			data,
		)
		return
	}

	if err != nil {
		catalogError(
			w, r, err, "/admin/users",
		)
		return
	}

	http.Redirect(
		w, r,
		"/admin/users",
		http.StatusSeeOther,
	)
}
