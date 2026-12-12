INSERT INTO departments (name) VALUES
    ('Администрация'), ('Информационные технологии'), ('Отдел кадров'), ('Финансы')
ON CONFLICT DO NOTHING;

INSERT INTO positions (name) VALUES
    ('Аналитик'), ('Бухгалтер'), ('Инженер'), ('Менеджер'), ('Специалист по кадрам'), ('Руководитель')
ON CONFLICT DO NOTHING;

INSERT INTO employees (full_name, personnel_no, department_id, position_id, hire_date, status)
SELECT seed.full_name, seed.number, d.id, p.id, seed.hired::date, seed.status
FROM (VALUES
    ('Алексеева Марина Игоревна', 'HR-1001', 'Отдел кадров', 'Специалист по кадрам', '2022-04-04', 'active'),
    ('Белов Артём Сергеевич', 'HR-1002', 'Информационные технологии', 'Инженер', '2023-08-21', 'active'),
    ('Васильева Анна Олеговна', 'HR-1003', 'Финансы', 'Бухгалтер', '2021-02-15', 'active'),
    ('Громов Денис Павлович', 'HR-1004', 'Администрация', 'Руководитель', '2020-06-01', 'active'),
    ('Егорова Вера Андреевна', 'HR-1005', 'Финансы', 'Аналитик', '2024-01-09', 'leave'),
    ('Ёлкин Михаил Романович', 'HR-1006', 'Информационные технологии', 'Инженер', '2022-10-10', 'dismissed'),
    ('Зайцева Елена Викторовна', 'HR-1007', 'Отдел кадров', 'Руководитель', '2021-11-18', 'active'),
    ('Ильин Максим Ильич', 'HR-1008', 'Информационные технологии', 'Аналитик', '2024-05-27', 'active'),
    ('Крылова София Денисовна', 'HR-1009', 'Администрация', 'Менеджер', '2023-03-13', 'dismissed'),
    ('Лебедев Никита Андреевич', 'HR-1010', 'Финансы', 'Бухгалтер', '2024-07-08', 'active'),
    ('Морозова Ирина Юрьевна', 'HR-1011', 'Информационные технологии', 'Инженер', '2025-02-03', 'leave'),
    ('Орлов Сергей Львович', 'HR-1012', 'Отдел кадров', 'Специалист по кадрам', '2025-06-16', 'active')
) AS seed(full_name, number, department, position, hired, status)
JOIN departments d ON lower(d.name) = lower(seed.department COLLATE ru_hr)
JOIN positions p ON lower(p.name) = lower(seed.position COLLATE ru_hr)
ON CONFLICT (personnel_no) DO NOTHING;
