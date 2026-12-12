const view = document.querySelector("#view");
const notice = document.querySelector("#notice");
const main = document.querySelector("#main");
const query = new URLSearchParams(location.search);
const path = location.pathname.replace(/%[0-9a-f]{2}/gi, (segment) => {
  const character = String.fromCharCode(parseInt(segment.slice(1), 16));
  return /[\w.~-]/.test(character) ? character : segment;
});

const roles = { hr: "Кадровик", admin: "Администратор", pending: "Ожидает роли" };
const roleOptions = Object.entries({ ...roles, pending: "Без роли" });
const statuses = { active: "Работает", leave: "В отпуске", dismissed: "Уволен" };
const directories = { departments: "Подразделения", positions: "Должности" };
const sorts = { name: "Фамилия, А–Я", "name-desc": "Фамилия, Я–А", recent: "Дата приёма, новые", oldest: "Дата приёма, давние" };
const notices = {
  registered: "Учётная запись создана. Войдите в систему.",
  created: "Сотрудник добавлен.",
  updated: "Изменения сохранены.",
  deleted: "Запись удалена.",
  directory: "Справочник обновлён.",
  role: "Роль успешно назначена.",
  logout: "Вы вышли из системы.",
};
let state;

const escapeHTML = (value) => String(value ?? "").replace(/[&<>"']/g, (character) => ({
  "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
})[character]);
const options = (entries, selected) => entries.map(([value, name]) =>
  `<option value="${escapeHTML(value)}"${String(value) === String(selected) ? " selected" : ""}>${escapeHTML(name)}</option>`).join("");
const items = (entries) => (entries ?? []).map(({ ID, Name }) => [ID, Name]);
const date = (value) => value.slice(0, 10).split("-").reverse().join(".");
const home = (role) => ({ hr: "/employees", admin: "/accounts", pending: "/waiting" }[role] ?? "/login");
const heading = (title, extra = "") => `<div class="heading"><h1>${escapeHTML(title)}</h1>${extra}</div>`;
const chip = (value, labels) => `<span class="chip ${escapeHTML(value)}">${escapeHTML(labels[value])}</span>`;
const button = (text, href, style = "") => `<a class="button ${style}" href="${escapeHTML(href)}">${escapeHTML(text)}</a>`;

function table(headings, rows) {
  return `<div class="table-scroll" tabindex="0"><table><thead><tr>
    ${headings.map((label) => `<th scope="col">${escapeHTML(label)}</th>`).join("")}
    </tr></thead><tbody>${rows.join("")}</tbody></table></div>`;
}

function facts(entries) {
  return `<dl class="facts">${entries.map(([key, value]) => `<div><dt>${escapeHTML(key)}</dt><dd class="preserve-lines">${value}</dd></div>`).join("")}</dl>`;
}

function show(title, content) {
  document.title = `${title} · Отдел кадров`;
  view.innerHTML = content;
  view.setAttribute("aria-busy", "false");
}

function alert(message, error = false) {
  notice.innerHTML = message ? `<div class="alert ${error ? "error" : "success"}" role="${error ? "alert" : "status"}">${escapeHTML(message)}</div>` : "";
}

function problem(status, title, message) {
  alert(message, true);
  show(title, `<section class="panel narrow message"><span class="error-code">${status}</span>
    <h1>${escapeHTML(title)}</h1>${button("На главную", "/", "primary")}</section>`);
}

async function api(endpoint, method = "GET", data) {
  const headers = { Accept: "application/json" };
  if (method !== "GET") headers["X-CSRF-Token"] = state.csrf;
  if (data !== undefined) headers["Content-Type"] = "application/json";
  const response = await fetch(`/api${endpoint}`, {
    method, headers, body: data === undefined ? undefined : JSON.stringify(data),
  });
  const payload = (response.headers.get("content-type") ?? "").includes("application/json") ? await response.json() : null;
  if (!response.ok) {
    const error = new Error(payload?.message ?? "Не удалось выполнить запрос. Попробуйте ещё раз.");
    error.status = response.status;
    error.code = payload?.code;
    throw error;
  }
  return payload;
}

function navigation(account) {
  main.classList.toggle("guest", !account);
  if (!account) return;
  const identity = document.querySelector("#identity");
  identity.innerHTML = `<span class="identity-text"><strong>${escapeHTML(account.Login)}</strong><span>${escapeHTML(roles[account.Role])}</span></span>
    <form method="post" data-action="logout"><button class="logout">Выйти</button></form>`;
  identity.hidden = false;
  const links = account.Role === "hr" ? [
    ["/employees", "Сотрудники"], ["/directory/departments", "Подразделения"],
    ["/directory/positions", "Должности"], ["/stats", "Статистика"],
  ] : account.Role === "admin" ? [["/accounts", "Учётные записи"]] : [];
  links.push(["/about", "Об авторе"]);
  const nav = document.querySelector("#navigation");
  nav.querySelector("nav").innerHTML = links.map(([href, text]) =>
    `<a href="${href}"${path === href || path.startsWith(`${href}/`) ? ' aria-current="page"' : ""}>${text}</a>`).join("");
  nav.hidden = false;
}

function authPage(isRegistration) {
  const title = isRegistration ? "Регистрация" : "Вход в HR-систему";
  show(title, `<section class="panel auth-panel"><h1>${title}</h1>
    ${isRegistration ? '<p class="muted">Доступ появится после назначения роли администратором.</p>' : ""}
    <form class="stack" method="post" data-action="${isRegistration ? "register" : "login"}">
      <label>Логин<input name="login" required maxlength="32" autocomplete="username" autocapitalize="none"${isRegistration ? ' minlength="3"' : ""}></label>
      <label>Пароль<input type="password" name="password" required autocomplete="${isRegistration ? "new-password" : "current-password"}"${isRegistration ? ' minlength="8"' : ""}></label>
      ${isRegistration ? '<label>Повторите пароль<input type="password" name="confirmation" required autocomplete="new-password"></label>' : ""}
      <button class="primary">${isRegistration ? "Создать учётную запись" : "Войти"}</button>
    </form>
    <p class="auth-link">${isRegistration ? 'Уже есть учётная запись? <a href="/login">Войти</a>' : 'Нет учётной записи? <a href="/register">Зарегистрироваться</a>'}</p>
    </section>`);
}

async function employeesPage() {
  const filters = new URLSearchParams();
  for (const key of ["q", "department", "status", "sort"]) {
    if (query.get(key)) filters.set(key, query.get(key));
  }
  const [employees, departments] = await Promise.all([
    api(`/employees?${filters}`), api("/directory/departments"),
  ]);
  const rows = (employees ?? []).map((employee) => `<tr>
    <th scope="row"><a class="employee-link" href="/employees/${employee.ID}">${escapeHTML(employee.Name)}</a></th>
    <td class="mono nowrap">${escapeHTML(employee.Number)}</td><td>${escapeHTML(employee.Department)}</td><td>${escapeHTML(employee.Position)}</td>
    <td class="nowrap">${date(employee.Hired)}</td><td>${chip(employee.Status, statuses)}</td></tr>`);
  show("Сотрудники", `
    ${heading("Сотрудники", button("Добавить сотрудника", "/employees/new", "primary"))}
    <form class="panel filters" action="/employees" method="get" aria-label="Поиск и фильтрация">
      <label class="search">Поиск<input type="search" name="q" value="${escapeHTML(query.get("q"))}" placeholder="ФИО или табельный номер" maxlength="150"></label>
      <label>Подразделение<select name="department">${options([["", "Все подразделения"], ...items(departments)], query.get("department") ?? "")}</select></label>
      <label>Статус<select name="status">${options([["", "Все статусы"], ...Object.entries(statuses)], query.get("status") ?? "")}</select></label>
      <label>Сортировка<select name="sort">${options(Object.entries(sorts), query.get("sort") || "name")}</select></label>
      <button class="primary">Найти</button>
    </form>
    <section class="panel table-panel" aria-labelledby="results-title">
      <div class="table-caption"><h2 id="results-title">Найдено записей <span class="count">${rows.length}</span></h2>
      ${filters.size ? '<a href="/employees">Сбросить параметры</a>' : ""}</div>
      ${rows.length ? table(["Сотрудник", "Табельный №", "Подразделение", "Должность", "Дата приёма", "Статус"], rows) :
        '<div class="empty"><h3>Сотрудники не найдены</h3><p>Измените поисковый запрос или сбросьте фильтры.</p></div>'}
    </section>`);
}

async function employeePage(id, action) {
  const employee = id ? await api(`/employees/${id}`) : {};
  const card = id ? `/employees/${id}` : "/employees";
  if (action === "delete") {
    show("Удалить сотрудника", `${heading("Удалить сотрудника")}
      <section class="panel narrow"><p>Карточка сотрудника <strong>${escapeHTML(employee.Name)}</strong> (${escapeHTML(employee.Number)}) будет удалена из реестра.</p>
        <form class="actions form-actions" method="post" data-action="deleteEmployee" data-id="${id}">
          <button class="danger">Подтвердить удаление</button>${button("Отмена", card)}
        </form></section>`);
    return;
  }
  if (action === "edit" || !id) {
    await employeeForm(employee, id, card);
    return;
  }
  const actions = `<div class="actions">${button("Редактировать", `${card}/edit`, "primary")}${button("Удалить", `${card}/delete`, "danger-outline")}</div>`;
  show(employee.Name, `<a class="back" href="/employees">← К реестру</a>${heading(employee.Name, actions)}
    <section class="panel narrow">${facts([
      ["Табельный номер", escapeHTML(employee.Number)], ["Подразделение", escapeHTML(employee.Department)],
      ["Должность", escapeHTML(employee.Position)], ["Дата приёма", date(employee.Hired)], ["Статус", chip(employee.Status, statuses)],
    ])}</section>`);
}

async function employeeForm(employee, id, card) {
  const [departments, positions] = await Promise.all([api("/directory/departments"), api("/directory/positions")]);
  const title = id ? "Редактировать сотрудника" : "Добавить сотрудника";
  const today = new Intl.DateTimeFormat("sv-SE", { timeZone: "Europe/Moscow", dateStyle: "short" }).format(new Date());
  show(title, `<a class="back" href="${card}">← ${id ? "К карточке" : "К реестру"}</a>${heading(title)}
    <section class="panel narrow">
      ${departments?.length && positions?.length ? `<form class="form-grid" method="post" data-action="saveEmployee" data-id="${id ?? ""}">
        <label class="full">ФИО<input name="name" value="${escapeHTML(employee.Name)}" placeholder="Фамилия Имя Отчество" required maxlength="150"></label>
        <label>Табельный номер<input name="number" value="${escapeHTML(employee.Number)}" placeholder="Например, HR-1240" required maxlength="24"></label>
        <label>Дата приёма<input type="date" name="hired" value="${employee.Hired?.slice(0, 10) ?? ""}" required min="1900-01-01" max="${today}"></label>
        <label>Подразделение<select name="department_id" required>${options([["", "Выберите подразделение"], ...items(departments)], employee.DepartmentID)}</select></label>
        <label>Должность<select name="position_id" required>${options([["", "Выберите должность"], ...items(positions)], employee.PositionID)}</select></label>
        <label>Статус<select name="status" required>${options([["", "Выберите статус"], ...Object.entries(statuses)], employee.Status)}</select></label>
        <div class="actions full form-actions"><button class="primary">${id ? "Сохранить изменения" : title}</button>${button("Отмена", card)}</div>
      </form>` : `<div class="message"><p>Перед добавлением сотрудника заполните справочники.</p>
        <div class="actions">${button("Подразделения", "/directory/departments")}${button("Должности", "/directory/positions")}</div></div>`}
    </section>`);
}

async function directoryPage(kind) {
  const base = `/directory/${kind}`;
  const entries = (await api(base)) ?? [];
  const edit = entries.find((entry) => String(entry.ID) === query.get("edit"));
  const remove = entries.find((entry) => String(entry.ID) === query.get("delete"));
  const rows = entries.map(({ ID, Name }) => `<tr><th scope="row">${escapeHTML(Name)}</th><td>
    ${remove?.ID === ID ? `<form class="inline" method="post" data-action="deleteDirectory" data-kind="${kind}" data-id="${ID}">
      <button class="danger">Подтвердить удаление</button><a href="${base}">Отмена</a></form>` :
      `<div class="inline"><a href="${base}?edit=${ID}">Изменить</a><a class="danger-link" href="${base}?delete=${ID}">Удалить</a></div>`}
    </td></tr>`);
  const title = directories[kind];
  show(title, `${heading(title)}<div class="split">
    <section class="panel table-panel" aria-label="${title}">
      ${rows.length ? table(["Название", "Действия"], rows) : '<div class="empty"><h3>Справочник пуст</h3></div>'}</section>
    <section class="panel"><h2>${edit ? "Изменить название" : "Новая запись"}</h2>
      <form class="stack" method="post" data-action="saveDirectory" data-kind="${kind}" data-id="${edit?.ID ?? ""}">
        <label>Название<input name="name" value="${escapeHTML(edit?.Name)}" maxlength="100" required></label>
        <div class="actions"><button class="primary">${edit ? "Сохранить" : "Добавить"}</button>${edit ? button("Отмена", base) : ""}</div>
      </form></section></div>`);
  if ((query.has("edit") && !edit) || (query.has("delete") && !remove)) alert("Запись не найдена.", true);
}

async function accountsPage() {
  const accounts = (await api("/accounts")) ?? [];
  const rows = accounts.map(({ ID, Login, Role, CreatedAt }) => `<tr><th scope="row">${escapeHTML(Login)}</th>
    <td class="nowrap">${date(CreatedAt)}</td><td>${chip(Role, roles)}</td><td>
    ${ID === state.account.ID ? '<span class="muted">Ваша учётная запись</span>' :
      `<form class="inline" method="post" data-action="changeRole" data-id="${ID}">
        <select name="role" aria-label="Роль для ${escapeHTML(Login)}">${options(roleOptions, Role)}</select><button>Сохранить</button>
      </form>`}</td></tr>`);
  show("Учётные записи", `${heading("Учётные записи")}
    <section class="panel table-panel">${table(["Логин", "Регистрация", "Текущая роль", "Назначение роли"], rows)}</section>`);
}

async function statisticsPage() {
  const { Total, Active, Users, Departments } = await api("/stats");
  const stats = [["Всего сотрудников", Total], ["Активные сотрудники", Active], ["Учётные записи", Users]];
  const bars = (Departments ?? []).map(({ Name, Count }) => `<li><div><span>${escapeHTML(Name)}</span><strong>${Count}</strong></div>
    <meter min="0" max="${Total || 1}" value="${Count}" aria-label="${escapeHTML(Name)}"></meter></li>`);
  show("Статистика", `${heading("Статистика")}<div class="stat-grid" aria-label="Сводные показатели">
    ${stats.map(([label, count]) => `<section class="panel stat"><h2>${label}</h2><strong>${count}</strong></section>`).join("")}
    </div><section class="panel chart"><h2>Сотрудники по подразделениям</h2>
    ${bars.length ? `<ul class="bars">${bars.join("")}</ul>` : '<p class="muted">В справочнике ещё нет подразделений.</p>'}</section>`);
}

function aboutPage() {
  const { Name, Group, Contact, Experience, Started, Finished } = state.author;
  const entries = [["ФИО", Name], ["Группа и учебное заведение", Group], ["Контакт", Contact],
    ["Опыт работы с технологиями", Experience], ["Начало проекта", Started], ["Завершение проекта", Finished]];
  show("Об авторе", `${heading("Об авторе")}<section class="panel narrow">
    ${facts(entries.map(([label, value]) => [label, escapeHTML(value)]))}</section>`);
}

async function renderPage() {
  state = await api("/session");
  const role = state.account?.Role;
  const employee = path.match(/^\/employees\/([1-9]\d*)(?:\/(edit|delete))?$/);
  const directory = path.match(/^\/directory\/(departments|positions)$/);
  const publicPage = path === "/login" || path === "/register";
  const hrPage = employee || directory || ["/employees", "/employees/new", "/stats"].includes(path);
  navigation(state.account);
  alert(notices[query.get("notice")]);
  if (path === "/" || (publicPage && role) || (path === "/waiting" && role && role !== "pending")) {
    location.replace(home(role));
  } else if (publicPage) {
    authPage(path === "/register");
  } else if ((hrPage || ["/waiting", "/about", "/accounts"].includes(path)) && !role) {
    location.replace("/login");
  } else if ((hrPage && role !== "hr") || (path === "/accounts" && role !== "admin")) {
    problem(403, "Доступ запрещён", "Текущая роль не даёт доступа к этому разделу.");
  } else if (path === "/waiting") {
    const title = "Ожидается назначение роли";
    show(title, `<section class="panel narrow message"><h1>${title}</h1>
      <p class="muted">Попросите администратора назначить роль для логина <strong>${escapeHTML(state.account.Login)}</strong>.</p>
      ${button("Обновить статус", "/waiting")}</section>`);
  } else if (path === "/about") {
    aboutPage();
  } else if (path === "/employees") {
    await employeesPage();
  } else if (path === "/employees/new") {
    await employeePage();
  } else if (employee) {
    await employeePage(employee[1], employee[2]);
  } else if (directory) {
    await directoryPage(directory[1]);
  } else if (path === "/accounts") {
    await accountsPage();
  } else if (path === "/stats") {
    await statisticsPage();
  } else {
    problem(404, "Страница не найдена", "Проверьте адрес или вернитесь на главную страницу.");
  }
}

const actions = {
  login: async (data) => home((await api("/login", "POST", data)).Role),
  register: async (data) => {
    await api("/register", "POST", data);
    return "/login?notice=registered";
  },
  logout: async () => {
    await api("/logout", "POST");
    return "/login?notice=logout";
  },
  saveEmployee: async (data, { id }) => {
    data.department_id = Number(data.department_id);
    data.position_id = Number(data.position_id);
    const result = await api(id ? `/employees/${id}` : "/employees", id ? "PUT" : "POST", data);
    return `/employees/${result.id}?notice=${id ? "updated" : "created"}`;
  },
  deleteEmployee: async (_, { id }) => {
    await api(`/employees/${id}`, "DELETE");
    return "/employees?notice=deleted";
  },
  saveDirectory: async (data, { kind, id }) => {
    await api(`/directory/${kind}${id ? `/${id}` : ""}`, id ? "PUT" : "POST", data);
    return `/directory/${kind}?notice=directory`;
  },
  deleteDirectory: async (_, { kind, id }) => {
    await api(`/directory/${kind}/${id}`, "DELETE");
    return `/directory/${kind}?notice=directory`;
  },
  changeRole: async (data, { id }) => {
    await api(`/accounts/${id}/role`, "PUT", data);
    return "/accounts?notice=role";
  },
};

document.addEventListener("submit", async (event) => {
  const form = event.target;
  const action = actions[form.dataset.action];
  if (!action) return;
  event.preventDefault();
  const submit = form.querySelector("button");
  if (submit.disabled) return;
  submit.disabled = true;
  alert("");
  try {
    location.assign(await action(Object.fromEntries(new FormData(form)), form.dataset));
  } catch (error) {
    if (error.code === "unauthorized") {
      location.replace("/login");
      return;
    }
    const messages = form.dataset.action === "saveEmployee" ? {
      duplicate: "Сотрудник с таким табельным номером уже существует.",
      reference: "Подразделение или должность больше недоступны. Выберите значение из списка.",
    } : form.dataset.action === "deleteDirectory" ? {
      reference: "Эта запись используется в карточках сотрудников.",
    } : form.dataset.action === "register" ? {
      duplicate: "Этот логин уже занят.",
    } : {};
    alert(messages[error.code] ?? error.message, true);
    submit.disabled = false;
  }
});

view.setAttribute("aria-busy", "true");
view.innerHTML = '<p class="muted" role="status">Загрузка…</p>';
renderPage().catch((error) => {
  if (error.code === "unauthorized") {
    location.replace("/login");
    return;
  }
  const titles = { 403: "Доступ запрещён", 404: "Запись не найдена", 422: "Некорректные данные" };
  problem(error.status ?? 500, titles[error.status] ?? "Не удалось открыть страницу", error.message);
});
