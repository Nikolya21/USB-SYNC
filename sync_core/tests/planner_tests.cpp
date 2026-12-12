#include "usb_sync/planner.hpp"

#include <iostream>
#include <stdexcept>

using namespace usb_sync;

namespace {

const Sha256 a{1}, b{2}, c{3};
const FileState missing = std::nullopt;

void check(const SyncRequest &request, const SyncPlan &expected, const char *scenario) {
  const auto plan = build_plan(request);
  if (plan.operations != expected.operations || plan.conflicts != expected.conflicts) {
    throw std::runtime_error(scenario);
  }
}

void check_conflict(Versions versions, ConflictKind kind) {
  check({{"independent", {a, b, a}}, {"report", versions}}, {{}, {{"report", kind}}},
        "conflict must block the whole plan");
}

} // namespace

int main() try {
  check({}, {}, "empty workspace");
  check({{"same", {a, a, a}},
         {"converged", {a, b, b}},
         {"gone", {a, missing, missing}},
         {"new", {missing, a, a}}},
        {}, "equal states");

  check({{"a", {a, b, a}},
         {"b", {a, a, c}},
         {"c", {a, missing, a}},
         {"d", {a, a, missing}},
         {"e", {missing, a, missing}},
         {"f", {missing, missing, b}}},
        {{{"a", Action::Upload},
          {"b", Action::Download},
          {"c", Action::DeleteRemote},
          {"d", Action::DeleteLocal},
          {"e", Action::Upload},
          {"f", Action::Download}},
         {}},
        "independent changes in both directions");

  check_conflict({a, b, c}, ConflictKind::BothModified);
  check_conflict({missing, a, b}, ConflictKind::BothCreated);
  check_conflict({a, b, missing}, ConflictKind::DeleteModify);
  check_conflict({a, missing, b}, ConflictKind::DeleteModify);
  check({{"docs", {missing, a, missing}}, {"docs/sub/a", {missing, missing, b}}},
        {{}, {{"docs/sub/a", ConflictKind::FileDirectory}}}, "file vs directory");
  return 0;
} catch (const std::exception &error) {
  std::cerr << error.what() << '\n';
  return 1;
}
