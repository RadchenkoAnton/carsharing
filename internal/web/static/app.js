"use strict";

/*
 * CarSharing — интерактивные элементы интерфейса.
 *
 * JavaScript используется исключительно для представления
 * данных и улучшения удобства работы с приложением.
 * Авторизация, изменение записей и расчёт итоговой стоимости
 * выполняются на сервере.
 */

(function () {
    const SVG_NS = "http://www.w3.org/2000/svg";

    const monthNames = [
        "Янв", "Фев", "Мар", "Апр",
        "Май", "Июн", "Июл", "Авг",
        "Сен", "Окт", "Ноя", "Дек"
    ];

    function makeSVG(tag, attributes, text) {
        const element = document.createElementNS(
            SVG_NS,
            tag
        );

        Object.entries(attributes || {}).forEach(
            ([name, value]) => {
                element.setAttribute(
                    name,
                    String(value)
                );
            }
        );

        if (text !== undefined) {
            element.textContent = String(text);
        }

        return element;
    }

    function parseCount(raw) {
        if (
            typeof raw !== "string" ||
            !/^[0-9]+$/.test(raw)
        ) {
            return null;
        }

        const value = Number(raw);

        if (
            !Number.isSafeInteger(value) ||
            value < 0
        ) {
            return null;
        }

        return value;
    }

    function formatCount(value) {
        return value.toLocaleString("ru-RU");
    }

    function monthLabel(value) {
        const match = /^([0-9]{4})-([0-9]{2})$/
            .exec(value);

        if (!match) {
            return value;
        }

        const month = Number(match[2]);

        if (month < 1 || month > 12) {
            return value;
        }

        return monthNames[month - 1] +
            " " + match[1].slice(2);
    }

    /*
     * Активная навигация.
     * Точный маршрут и вложенные страницы относятся
     * к одному функциональному разделу.
     */
    function setupNavigation() {
        const path = window.location.pathname;

        const links = document.querySelectorAll(
            ".app-header nav a"
        );

        let current = null;
        let longestMatch = -1;

        links.forEach((link) => {
            const target = new URL(
                link.href,
                window.location.origin
            );

            if (
                target.origin !==
                window.location.origin
            ) {
                return;
            }

            const base = target.pathname;

            const matches = base === "/"
                ? path === "/"
                : path === base ||
                    path.startsWith(base + "/");

            const adminCars =
                base === "/cars" &&
                path.startsWith("/admin/cars/");

            if (
                (matches || adminCars) &&
                base.length > longestMatch
            ) {
                current = link;
                longestMatch = base.length;
            }

            link.removeAttribute("aria-current");
        });

        if (current) {
            current.setAttribute(
                "aria-current",
                "page"
            );
        }
    }

    /*
     * Подтверждение потенциально необратимых действий.
     * Отмена не должна отправлять HTTP-запрос.
     */
    function setupConfirmations() {
        const forms = document.querySelectorAll(
            "form[data-confirm]"
        );

        forms.forEach((form) => {
            form.addEventListener(
                "submit",
                (event) => {
                    if (event.defaultPrevented) {
                        return;
                    }

                    const message =
                        form.dataset.confirm;

                    if (
                        message &&
                        !window.confirm(message)
                    ) {
                        event.preventDefault();
                    }
                }
            );
        });
    }

    /*
     * Отображение пароля включается только
     * по явному действию пользователя.
     */
    function setupPasswordVisibility() {
        const fields = document.querySelectorAll(
            'input[type="password"]'
        );

        fields.forEach((field) => {
            if (!field.id) {
                return;
            }

            const wrapper =
                document.createElement("div");

            wrapper.className = "password-field";

            field.parentNode.insertBefore(
                wrapper,
                field
            );

            wrapper.appendChild(field);

            const button =
                document.createElement("button");

            button.type = "button";

            button.className =
                "password-toggle button-secondary";

            button.textContent = "Показать";

            button.setAttribute(
                "aria-controls",
                field.id
            );

            button.setAttribute(
                "aria-pressed",
                "false"
            );

            button.setAttribute(
                "aria-label",
                "Показать пароль"
            );

            button.addEventListener(
                "click",
                () => {
                    const visible =
                        field.type === "password";

                    field.type = visible
                        ? "text"
                        : "password";

                    button.textContent = visible
                        ? "Скрыть"
                        : "Показать";

                    button.setAttribute(
                        "aria-pressed",
                        String(visible)
                    );

                    button.setAttribute(
                        "aria-label",
                        visible
                            ? "Скрыть пароль"
                            : "Показать пароль"
                    );
                }
            );

            wrapper.appendChild(button);

            if (field.form) {
                field.form.addEventListener(
                    "submit",
                    () => {
                        field.type = "password";

                        button.textContent =
                            "Показать";

                        button.setAttribute(
                            "aria-pressed",
                            "false"
                        );

                        button.setAttribute(
                            "aria-label",
                            "Показать пароль"
                        );
                    }
                );
            }
        });
    }

    /*
     * Гистограмма строится по существующей
     * серверной таблице месячной статистики.
     */
    function setupMonthlyChart() {
        const table = document.getElementById(
            "monthly-rentals"
        );

        const container = document.getElementById(
            "monthly-chart"
        );

        if (!table || !container) {
            return;
        }

        const rows = Array.from(
            table.querySelectorAll(
                "tbody tr[data-month][data-count]"
            )
        );

        const data = rows.map((row) => ({
            month: row.dataset.month,
            count: parseCount(row.dataset.count)
        }));

        if (
            data.length === 0 ||
            data.length > 12 ||
            data.some(
                (item) => item.count === null ||
                    !/^[0-9]{4}-(0[1-9]|1[0-2])$/
                        .test(item.month)
            )
        ) {
            return;
        }

        const width = 760;
        const height = 300;

        const left = 74;
        const right = 24;
        const top = 32;
        const bottom = 64;

        const plotWidth =
            width - left - right;

        const plotHeight =
            height - top - bottom;

        const baseline = top + plotHeight;

        const maximum = Math.max(
            1,
            ...data.map((item) => item.count)
        );

        const svg = makeSVG("svg", {
            viewBox: `0 0 ${width} ${height}`,
            role: "img",
            "aria-labelledby": "monthly-chart-title",
            class: "statistics-chart"
        });

        svg.appendChild(
            makeSVG(
                "title",
                { id: "monthly-chart-title" },
                "Количество начатых аренд по месяцам"
            )
        );

        const ticks = Math.min(4, maximum);

        for (let i = 0; i <= ticks; i++) {
            const value = Math.round(
                maximum * (i / ticks)
            );

            const y = baseline -
                (value / maximum) * plotHeight;

            svg.appendChild(
                makeSVG("line", {
                    x1: left,
                    y1: y,
                    x2: width - right,
                    y2: y,
                    class: "chart-grid-line"
                })
            );

            svg.appendChild(
                makeSVG("text", {
                    x: left - 10,
                    y: y + 4,
                    "text-anchor": "end",
                    class: "chart-axis-label"
                }, formatCount(value))
            );
        }

        const slotWidth =
            plotWidth / data.length;

        const barWidth = Math.min(
            32,
            slotWidth * 0.58
        );

        data.forEach((item, index) => {
            const center =
                left +
                slotWidth * (index + 0.5);

            const barHeight =
                (item.count / maximum) *
                plotHeight;

            const visibleHeight = item.count === 0
                ? 2
                : Math.max(2, barHeight);

            const y =
                baseline - visibleHeight;

            const bar = makeSVG("rect", {
                x: center - barWidth / 2,
                y: y,
                width: barWidth,
                height: visibleHeight,
                rx: 4,
                class: item.count === 0
                    ? "chart-bar chart-bar-zero"
                    : "chart-bar",
                "data-count": item.count
            });

            bar.appendChild(
                makeSVG(
                    "title",
                    {},
                    item.month + ": " +
                        formatCount(item.count)
                )
            );

            svg.appendChild(bar);

            svg.appendChild(
                makeSVG("text", {
                    x: center,
                    y: y - 8,
                    "text-anchor": "middle",
                    class: "chart-value-label"
                }, formatCount(item.count))
            );

            svg.appendChild(
                makeSVG("text", {
                    x: center,
                    y: baseline + 25,
                    "text-anchor": "middle",
                    class: "chart-axis-label"
                }, monthLabel(item.month))
            );
        });

        container.appendChild(svg);

        container.hidden = false;
    }

    /*
     * Горизонтальная диаграмма популярности.
     * Данные извлекаются из серверной таблицы.
     */
    function setupPopularChart() {
        const table = document.getElementById(
            "popular-cars"
        );

        const container = document.getElementById(
            "popular-chart"
        );

        if (!table || !container) {
            return;
        }

        const rows = Array.from(
            table.querySelectorAll(
                "tbody tr[data-count]"
            )
        );

        const data = rows.map((row) => {
            const cell = row.querySelector("td");

            return {
                name: cell
                    ? cell.textContent.trim()
                    : "",
                count: parseCount(row.dataset.count)
            };
        });

        if (
            data.length === 0 ||
            data.length > 5 ||
            data.some(
                (item) => item.count === null ||
                    item.name === ""
            )
        ) {
            return;
        }

        const width = 680;
        const left = 16;
        const right = 50;
        const rowHeight = 72;

        const height =
            data.length * rowHeight + 12;

        const plotWidth =
            width - left - right;

        const maximum = Math.max(
            1,
            ...data.map((item) => item.count)
        );

        const svg = makeSVG("svg", {
            viewBox: `0 0 ${width} ${height}`,
            role: "img",
            "aria-labelledby": "popular-chart-title",
            class: "statistics-chart"
        });

        svg.appendChild(
            makeSVG(
                "title",
                { id: "popular-chart-title" },
                "Популярность автомобилей по завершённым арендам"
            )
        );

        data.forEach((item, index) => {
            const y = index * rowHeight;

            const shortName = Array.from(
                item.name
            ).length > 55
                ? Array.from(item.name)
                    .slice(0, 52).join("") + "…"
                : item.name;

            const label = makeSVG("text", {
                x: left,
                y: y + 20,
                class: "chart-car-label"
            }, shortName);

            label.appendChild(
                makeSVG(
                    "title",
                    {},
                    item.name
                )
            );

            svg.appendChild(label);

            svg.appendChild(
                makeSVG("rect", {
                    x: left,
                    y: y + 32,
                    width: plotWidth,
                    height: 16,
                    rx: 6,
                    class: "chart-track"
                })
            );

            const barWidth =
                item.count / maximum *
                plotWidth;

            svg.appendChild(
                makeSVG("rect", {
                    x: left,
                    y: y + 32,
                    width: barWidth,
                    height: 16,
                    rx: 6,
                    class: "chart-bar",
                    "data-count": item.count
                })
            );

            svg.appendChild(
                makeSVG("text", {
                    x: width - 8,
                    y: y + 45,
                    "text-anchor": "end",
                    class: "chart-value-label"
                }, formatCount(item.count))
            );
        });

        container.appendChild(svg);

        container.hidden = false;
    }

    /*
     * Точная запись неотрицательной суммы в копейках.
     * BigInt позволяет избежать ошибок float64
     * при денежных вычислениях.
     */
    function formatKopecks(value) {
        const whole = value / 100n;
        const fraction = value % 100n;

        return whole.toLocaleString("ru-RU") +
            "," +
            fraction.toString().padStart(2, "0") +
            " ₽";
    }

    function formatElapsed(seconds) {
        const hours = Math.floor(seconds / 3600);

        const minutes = Math.floor(
            (seconds % 3600) / 60
        );

        const remainder = seconds % 60;

        return [
            String(hours).padStart(2, "0"),
            String(minutes).padStart(2, "0"),
            String(remainder).padStart(2, "0")
        ].join(":");
    }

    /*
     * Таймер активной аренды.
     *
     * Отсчёт начинается с полученного от сервера
     * времени формирования страницы, затем используется
     * монотонный таймер браузера.
     *
     * Это приблизительная оценка. Она не учитывает
     * полностью задержку получения HTML и возможные
     * изменения аренды в другой сессии.
     */
    function setupRentalTimers() {
        const timers = document.querySelectorAll(
            "[data-rental-timer]"
        );

        timers.forEach((timer) => {
            const rawStart =
                timer.dataset.startedMs;

            const rawServer =
                timer.dataset.serverMs;

            const rawRate =
                timer.dataset.priceKopecks;

            const started = parseCount(rawStart);

            const serverTime = parseCount(
                rawServer
            );

            if (
                started === null ||
                serverTime === null ||
                serverTime < started ||
                typeof rawRate !== "string" ||
                !/^[0-9]+$/.test(rawRate)
            ) {
                return;
            }

            const rate = BigInt(rawRate);

            if (rate <= 0n) {
                return;
            }

            const elapsedOutput =
                timer.querySelector(
                    "[data-elapsed]"
                );

            const priceOutput =
                timer.querySelector(
                    "[data-estimated-cost]"
                );

            if (!elapsedOutput || !priceOutput) {
                return;
            }

            const initialElapsed =
                serverTime - started;

            const initialPerformance =
                performance.now();

            function update() {
                const delta = Math.max(
                    0,
                    performance.now() -
                        initialPerformance
                );

                const elapsed =
                    initialElapsed + delta;

                const seconds = Math.floor(
                    elapsed / 1000
                );

                const billableMinutes = BigInt(
                    Math.max(
                        1,
                        Math.ceil(elapsed / 60000)
                    )
                );

                elapsedOutput.textContent =
                    formatElapsed(seconds);

                priceOutput.textContent =
                    formatKopecks(
                        billableMinutes * rate
                    );
            }

            update();

            timer.hidden = false;

            window.setInterval(update, 1000);
        });
    }

    function initialize() {
        setupNavigation();
        setupConfirmations();
        setupPasswordVisibility();
        setupMonthlyChart();
        setupPopularChart();
        setupRentalTimers();
    }

    if (document.readyState === "loading") {
        document.addEventListener(
            "DOMContentLoaded",
            initialize,
            { once: true }
        );
    } else {
        initialize();
    }
})();
