# Планировщик USB-SYNC

Библиотека `sync_core` на C++23 сравнивает три снимка. Программа `sync-core`
принимает один запрос по stdin и возвращает план по stdout. Вызов из Go
находится в [planner_client.go](../syncEngine/planner_client.go).
Планировщик не читает пользовательские файлы и не выполняет операции.
Кнопки Push и Pull пока используют прежний односторонний планировщик Go.

## Сборка и тесты

Откройте корневой `CMakeLists.txt` в CLion или выполните из корня репозитория

```sh
cmake -S . -B build -DCMAKE_BUILD_TYPE=Release
cmake --build build --config Release
ctest --test-dir build -C Release --output-on-failure
```

Нужны CMake 3.24+ и компилятор C++23. Для CLI CMake ищет установленную
`nlohmann_json` версии 3.11+ или скачивает 3.12.0 с проверкой SHA-256.
Для автономной сборки ядра укажите `-DUSB_SYNC_BUILD_CLI=OFF` при конфигурации.
Если CMake нашёл Go 1.27 в PATH, CTest также запустит тест `go_planner` с реальным CLI.

Для отдельного теста или замера из корня проекта задайте переменную окружения
`SYNC_CORE_EXE` с абсолютным путём к собранному `sync-core`.
При сборке через Visual Studio это обычно `build/sync_core/Release/sync-core.exe`.

```sh
go test -v -count=1 ./syncEngine
go test -bench=PlannerProcess -benchmem ./syncEngine
```

## Стиль и CI

Правила C++ заданы в [`.clang-format`](../.clang-format) и [`.clang-tidy`](../.clang-tidy).
Используем стиль LLVM, два пробела и строки до 100 символов. В CLion можно
включить ClangFormat для проекта и использовать обычную команду Reformat Code.

Если при конфигурации CMake нашёл `clang-format-18` или `clang-format` в PATH,
доступны две цели. Первая форматирует исходники, заголовки и тесты C++,
вторая проверяет их без записи.

```sh
cmake --build build --target format
cmake --build build --target format-check
```

При каждом push и pull request [GitHub Actions](../.github/workflows/ci.yml)
проверяет форматирование C++ и Go, собирает C++ с clang-tidy и запускает тесты
на Linux и Windows x64. В Windows также выполняются `go vet ./...` и тесты
всех пакетов Go с собранным `sync-core.exe`. В Linux для C++ используется LLVM 18.

Для локальной проверки clang-tidy с Makefiles или Ninja используйте отдельную
сборку. Если установлен только `clang-tidy-18`, укажите это имя в команде.

```sh
cmake -S . -B cmake-build-lint -DCMAKE_CXX_CLANG_TIDY=clang-tidy
cmake --build cmake-build-lint --parallel
```

## Вызов из Go

```go
plan, err := syncengine.BuildSyncPlanCPP(ctx, absoluteExePath, syncengine.ThreeWayRequest{
    Base:   base.Entries,
    Local:  localFiles,
    Remote: usbManifest.Entries,
})
```

Все три карты относятся к одному рабочему пространству. `Base` хранит последнее
успешно согласованное состояние конкретного ПК. `Local` получается при сканировании.
`Remote` описывает всё опубликованное дерево, включая пути, чьих байтов уже нет на USB.
Ключ карты — относительный UTF-8 путь с разделителем `/`. Сравнение учитывает регистр.
Вызывающий код отвечает за проверку совместимости имён с целевой файловой системой.

Отсутствующий снимок (`nil`) вызывает ошибку. Пустая карта — известный пустой снимок.
Перед вызовом отдельно проверьте наличие истории. Текущая функция `LoadManifest`
возвращает пустую карту и для отсутствующего файла. Первичная привязка и восстановление
утраченной истории требуют отдельного решения пользователя.

## JSON, версия 1

В `files` передаётся по одной записи на каждый путь из объединения трёх снимков.
Все три поля обязательны. Значение — SHA-256 в виде 64 строчных шестнадцатеричных
символов или `null` при отсутствии файла. Например, на ПК добавлен пустой файл.

```json
{
  "version": 1,
  "files": [{
    "path": "docs/notes.txt",
    "base": null,
    "local": "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
    "remote": null
  }]
}
```

```json
{
  "version": 1,
  "operations": [{"path": "docs/notes.txt", "action": "upload"}],
  "conflicts": []
}
```

| Условие | Решение |
|---|---|
| Local и Remote совпадают | Пропустить путь |
| Изменился только Local | `upload` или `delete_remote` |
| Изменился только Remote | `download` или `delete_local` |
| Стороны независимо создали разные версии | `both_created` |
| Стороны изменили файл по-разному | `both_modified` |
| Удаление на одной стороне и правка на другой | `delete_modify` |
| Итоговое дерево содержит файл и вложенный в него путь | `file_directory` |

Конфликт имеет вид `{"path":"docs/a.txt","kind":"both_modified"}`.
При любом конфликте `operations` пуст. После разрешения конфликтов нужен новый план.
При ошибке входных данных процесс возвращает ненулевой код и пишет причину в stderr.

Операции перечислены по путям. Порядок безопасного выполнения определяет исполнитель.
До записи он должен проверить актуальность снимков и наличие нужных байтов.
Обновлять `Base` можно только после проверки результата всего сеанса.
