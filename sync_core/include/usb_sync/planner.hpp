#pragma once

#include "usb_sync/models.hpp"

namespace usb_sync {

// Чистая функция. Входные пути должны быть нормализованы и разделены '/'.
// При первичной привязке вызывающий код сначала устанавливает общую базу.
[[nodiscard]] SyncPlan build_plan(const SyncRequest &request);

} // namespace usb_sync
