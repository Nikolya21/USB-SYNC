#pragma once

#include <array>
#include <cstdint>
#include <map>
#include <optional>
#include <string>
#include <vector>

namespace usb_sync {

using Sha256 = std::array<std::uint8_t, 32>;
using FileState = std::optional<Sha256>; // nullopt означает отсутствие файла

struct Versions {
  FileState base;   // Последняя общая версия для этого ПК
  FileState local;  // Результат сканирования ПК
  FileState remote; // Опубликованный манифест USB
};

// Объединение путей трёх снимков. Каждый относительный путь встречается один раз.
using SyncRequest = std::map<std::string, Versions>;

enum class Action { Upload, Download, DeleteLocal, DeleteRemote };

struct Operation {
  std::string path;
  Action action;
  bool operator==(const Operation &) const = default;
};

enum class ConflictKind { BothCreated, BothModified, DeleteModify, FileDirectory };

struct Conflict {
  std::string path;
  ConflictKind kind;
  bool operator==(const Conflict &) const = default;
};

struct SyncPlan {
  // При любом конфликте операции всего сеанса блокируются
  std::vector<Operation> operations;
  std::vector<Conflict> conflicts;
};

} // namespace usb_sync
