#include "usb_sync/planner.hpp"

#include <nlohmann/json.hpp>

#include <iostream>
#include <stdexcept>
#include <string_view>

namespace {

using namespace usb_sync;
using Json = nlohmann::json;

unsigned hex_digit(char c) {
  if (c >= '0' && c <= '9')
    return c - '0';
  if (c >= 'a' && c <= 'f')
    return c - 'a' + 10;
  throw std::invalid_argument("expected lowercase SHA-256 hex");
}

FileState read_state(const Json &value) {
  if (value.is_null())
    return std::nullopt;
  const auto &hex = value.get_ref<const std::string &>();
  Sha256 hash;
  if (hex.size() != 2 * hash.size())
    throw std::invalid_argument("invalid SHA-256 length");
  for (std::size_t i = 0; i < hash.size(); ++i) {
    hash[i] = static_cast<std::uint8_t>(16 * hex_digit(hex[2 * i]) + hex_digit(hex[2 * i + 1]));
  }
  return hash;
}

bool valid_path(std::string_view path) {
  if (path.find_first_of("\\:") != path.npos || path.contains('\0'))
    return false;
  while (true) {
    const auto end = path.find('/');
    const auto part = path.substr(0, end);
    if (part.empty() || part == "." || part == "..")
      return false;
    if (end == path.npos)
      return true;
    path.remove_prefix(end + 1);
  }
}

SyncRequest read_request(const Json &message) {
  if (!message.at("version").is_number_integer() || message.at("version") != 1) {
    throw std::invalid_argument("unsupported planner protocol version");
  }
  SyncRequest request;
  for (const auto &file : message.at("files").get_ref<const Json::array_t &>()) {
    const auto &path = file.at("path").get_ref<const std::string &>();
    if (!valid_path(path))
      throw std::invalid_argument("invalid relative path");
    Versions states{read_state(file.at("base")), read_state(file.at("local")),
                    read_state(file.at("remote"))};
    if (!request.emplace(path, states).second)
      throw std::invalid_argument("duplicate path");
  }
  return request;
}

const char *name(Action action) {
  switch (action) {
  case Action::Upload:
    return "upload";
  case Action::Download:
    return "download";
  case Action::DeleteLocal:
    return "delete_local";
  case Action::DeleteRemote:
    return "delete_remote";
  }
  throw std::logic_error("unknown action");
}

const char *name(ConflictKind kind) {
  switch (kind) {
  case ConflictKind::BothCreated:
    return "both_created";
  case ConflictKind::BothModified:
    return "both_modified";
  case ConflictKind::DeleteModify:
    return "delete_modify";
  case ConflictKind::FileDirectory:
    return "file_directory";
  }
  throw std::logic_error("unknown conflict");
}

Json response(const SyncPlan &plan) {
  Json result{{"version", 1}, {"operations", Json::array()}, {"conflicts", Json::array()}};
  for (const auto &op : plan.operations) {
    result["operations"].push_back({{"path", op.path}, {"action", name(op.action)}});
  }
  for (const auto &conflict : plan.conflicts) {
    result["conflicts"].push_back({{"path", conflict.path}, {"kind", name(conflict.kind)}});
  }
  return result;
}

} // namespace

int main() try {
  std::ios::sync_with_stdio(false);
  const auto request = read_request(Json::parse(std::cin));
  std::cout << response(usb_sync::build_plan(request)).dump() << '\n';
  return std::cout ? 0 : 1;
} catch (const std::exception &error) {
  std::cerr << "sync-core: " << error.what() << '\n';
  return 1;
}
