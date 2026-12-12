#include "usb_sync/planner.hpp"

#include <set>
#include <string_view>

namespace usb_sync {

SyncPlan build_plan(const SyncRequest &request) {
  SyncPlan plan;
  std::set<std::string_view> target_files;

  for (const auto &[path, versions] : request) {
    const auto &[base, local, remote] = versions;
    if (local == remote) {
      if (local)
        target_files.insert(path);
    } else if (local == base) {
      plan.operations.push_back({path, remote ? Action::Download : Action::DeleteLocal});
      if (remote)
        target_files.insert(path);
    } else if (remote == base) {
      plan.operations.push_back({path, local ? Action::Upload : Action::DeleteRemote});
      if (local)
        target_files.insert(path);
    } else {
      auto kind = ConflictKind::BothModified;
      if (!base)
        kind = ConflictKind::BothCreated;
      else if (!local || !remote)
        kind = ConflictKind::DeleteModify;
      plan.conflicts.push_back({path, kind});
    }
  }

  // Независимые добавления "docs" и "docs/a.txt" несовместимы в одном дереве.
  for (const auto path : target_files) {
    for (auto pos = path.find('/'); pos != path.npos; pos = path.find('/', pos + 1)) {
      if (target_files.contains(path.substr(0, pos))) {
        plan.conflicts.push_back({std::string(path), ConflictKind::FileDirectory});
        break;
      }
    }
  }
  if (!plan.conflicts.empty())
    plan.operations.clear();
  return plan;
}

} // namespace usb_sync
