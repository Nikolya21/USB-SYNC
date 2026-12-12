const usbStatusDot = document.getElementById("usbStatusDot");
const pcModelChip = document.getElementById("pcModelChip");

const usbInsertedModal = document.getElementById("usbInsertedModal");
const usbInsertedText = document.getElementById("usbInsertedText");
const closeUsbInsertedBtn = document.getElementById("closeUsbInsertedBtn");

const usbRemovedModal = document.getElementById("usbRemovedModal");
const usbRemovedText = document.getElementById("usbRemovedText");
const closeUsbRemovedBtn = document.getElementById("closeUsbRemovedBtn");

const wrongPasswordAlert = document.getElementById("wrongPasswordAlert");
const wrongPasswordTitle = document.getElementById("wrongPasswordTitle");
const wrongPasswordText = document.getElementById("wrongPasswordText");
const closeWrongPasswordBtn = document.getElementById("closeWrongPasswordBtn");

const setupPasswordModal = document.getElementById("setupPasswordModal");
const setupPasswordForm = document.getElementById("setupPasswordForm");
const newPasswordInput = document.getElementById("newPasswordInput");
const confirmPasswordInput = document.getElementById("confirmPasswordInput");
const setupError = document.getElementById("setupError");

const unlockPasswordModal = document.getElementById("unlockPasswordModal");
const unlockPasswordForm = document.getElementById("unlockPasswordForm");
const unlockPasswordInput = document.getElementById("unlockPasswordInput");
const unlockError = document.getElementById("unlockError");

const authorizedVaultCard = document.getElementById("authorizedVaultCard");
const driveRootBadge = document.getElementById("driveRootBadge");
const authorizedPcDesc = document.getElementById("authorizedPcDesc");
const registeredPcsList = document.getElementById("registeredPcsList");

const folderUnlinkedState = document.getElementById("folderUnlinkedState");
const folderLinkedState = document.getElementById("folderLinkedState");
const selectFolderBtn = document.getElementById("selectFolderBtn");
const initBaseBtn = document.getElementById("initBaseBtn");
const previewBtn = document.getElementById("previewBtn");
const syncPreview = document.getElementById("syncPreview");
const previewTitle = document.getElementById("previewTitle");
const previewNote = document.getElementById("previewNote");
const closePreviewBtn = document.getElementById("closePreviewBtn");
const applySyncBtn = document.getElementById("applySyncBtn");
const previewRevisions = document.getElementById("previewRevisions");
const previewMessage = document.getElementById("previewMessage");
const previewGroups = document.getElementById("previewGroups");
const metadataOnlyNote = document.getElementById("metadataOnlyNote");
const linkedLocalPath = document.getElementById("linkedLocalPath");
const linkedUsbPath = document.getElementById("linkedUsbPath");

const pushDataBtn = document.getElementById("pushDataBtn");
const pullDataBtn = document.getElementById("pullDataBtn");

const statusBox = document.getElementById("statusBox");

const PC_ICON_SVG = `
  <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <rect x="2" y="3" width="20" height="14" rx="2" ry="2"></rect>
    <line x1="8" y1="21" x2="16" y2="21"></line>
    <line x1="12" y1="17" x2="12" y2="21"></line>
  </svg>
`;

function hideAllCards() {
  setupPasswordModal.classList.add("is-hidden");
  unlockPasswordModal.classList.add("is-hidden");
  authorizedVaultCard.classList.add("is-hidden");
}

function showAlert(title, message) {
  wrongPasswordTitle.textContent = title || "Ошибка";
  wrongPasswordText.textContent = message || "Произошла неизвестная ошибка.";
  wrongPasswordAlert.classList.add("is-visible");
}

function hideAlert() {
  wrongPasswordAlert.classList.remove("is-visible");
}

function showStatus(text) {
  statusBox.textContent = text;
  statusBox.classList.add("is-visible");
}

function hideStatus() {
  statusBox.textContent = "";
  statusBox.classList.remove("is-visible");
}

function setInlineError(el, msg) {
  if (!msg) {
    el.textContent = "";
    el.classList.remove("is-visible");
    return;
  }
  el.textContent = msg;
  el.classList.add("is-visible");
}

let linkedFolder = null;
let syncBusy = false;

function updateSyncButtons() {
  const ready = Boolean(linkedFolder?.locked);
  const canPreview = ready && !linkedFolder.needs_base;
  previewBtn.classList.toggle("is-hidden", !canPreview);
  previewBtn.disabled = syncBusy || !canPreview;
  pushDataBtn.disabled = syncBusy || !ready;
  pullDataBtn.disabled = syncBusy || !ready || linkedFolder.metadata_only;
}

function applyFolderLinkInfo(info) {
  const isLocked = Boolean(info && info.locked);
  linkedFolder = info;

  folderUnlinkedState.classList.toggle("is-hidden", isLocked);
  folderLinkedState.classList.toggle("is-hidden", !isLocked);

  updateSyncButtons();
  initBaseBtn.classList.toggle("is-hidden", !isLocked || !info.needs_base);
  metadataOnlyNote.classList.toggle("is-hidden", !isLocked || !info.metadata_only);

  if (isLocked) {
    linkedLocalPath.textContent = info.local_path || "—";
    linkedUsbPath.textContent = info.usb_folder_path || "—";
  } else {
    linkedLocalPath.textContent = "—";
    linkedUsbPath.textContent = "—";
  }
}

async function syncFolderLinkState() {
  if (
      window.go &&
      window.go.main &&
      window.go.main.App &&
      typeof window.go.main.App.GetFolderLinkInfo === "function"
  ) {
    try {
      const info = await window.go.main.App.GetFolderLinkInfo();
      applyFolderLinkInfo(info);
    } catch (err) {
      showAlert("Ошибка проверки папки", String(err));
    }
  }
}

function renderRegisteredPCs(pcs) {
  registeredPcsList.innerHTML = "";
  const list = Array.isArray(pcs) ? pcs : [];

  if (list.length === 0) {
    const empty = document.createElement("div");
    empty.className = "pc-item__meta";
    empty.textContent = "Список зарегистрированных устройств пуст.";
    registeredPcsList.appendChild(empty);
    return;
  }

  for (const pc of list) {
    const item = document.createElement("div");
    item.className = pc.is_current ? "pc-item pc-item--current" : "pc-item";

    const iconWrap = document.createElement("div");
    iconWrap.className = "pc-item__icon";
    iconWrap.innerHTML = PC_ICON_SVG;

    const body = document.createElement("div");
    body.className = "pc-item__body";

    const header = document.createElement("div");
    header.className = "pc-item__header";

    const name = document.createElement("div");
    name.className = "pc-item__name";
    name.textContent = pc.model || "Неизвестный ПК";
    header.appendChild(name);

    if (pc.is_current) {
      const badge = document.createElement("span");
      badge.className = "pc-item__badge";
      badge.textContent = "Этот ПК";
      header.appendChild(badge);
    }

    const folderMeta = document.createElement("div");
    folderMeta.className = "pc-item__meta";
    folderMeta.textContent = pc.folder_path
        ? `Папка: ${pc.folder_path}`
        : "Папка синхронизации ещё не привязана";

    const hwidMeta = document.createElement("div");
    hwidMeta.className = "pc-item__hwid";
    const shortHwid = pc.hwid ? `${pc.hwid.slice(0, 8)}…${pc.hwid.slice(-8)}` : "";
    hwidMeta.textContent = shortHwid ? `HWID: ${shortHwid}` : "";

    body.appendChild(header);
    body.appendChild(folderMeta);
    if (shortHwid) {
      body.appendChild(hwidMeta);
    }

    item.appendChild(iconWrap);
    item.appendChild(body);
    registeredPcsList.appendChild(item);
  }
}

async function applyAuthState(state) {
  if (!state) return;

  syncPreview.close();
  applyFolderLinkInfo(null);
  if (state.pc_model) {
    pcModelChip.textContent = state.pc_model;
  }

  usbStatusDot.classList.toggle("is-online", Boolean(state.connected));
  hideAllCards();

  if (!state.connected || state.status === "disconnected") {
    usbInsertedModal.classList.remove("is-visible");
    hideAlert();
    hideStatus();
    usbRemovedText.textContent =
        "USB-накопитель отключён. Действия с хранилищем приостановлены.";
    usbRemovedModal.classList.add("is-visible");
    return;
  }

  usbRemovedModal.classList.remove("is-visible");
  const driveSuffix = state.drive_root ? ` (${state.drive_root})` : "";
  usbInsertedText.textContent = `USB-накопитель${driveSuffix} подключён.`;
  usbInsertedModal.classList.add("is-visible");

  if (state.status === "uninitialized") {
    hideAlert();
    setupPasswordModal.classList.remove("is-hidden");
    return;
  }

  if (state.status === "password_required") {
    hideAlert();
    unlockPasswordModal.classList.remove("is-hidden");
    return;
  }

  if (state.status === "authorized") {
    hideAlert();
    driveRootBadge.textContent = state.drive_root || "USB";
    const count = Array.isArray(state.registered_pcs) ? state.registered_pcs.length : 0;
    authorizedPcDesc.textContent = `В ленте накопителя записано устройств: ${count}. Ввод пароля не требуется.`;
    renderRegisteredPCs(state.registered_pcs);
    authorizedVaultCard.classList.remove("is-hidden");
    await syncFolderLinkState();
    return;
  }

  if (state.status === "error") {
    showAlert("Ошибка проверки флешки", state.error || "Файл контейнера повреждён.");
  }
}

closeUsbInsertedBtn.addEventListener("click", () => {
  usbInsertedModal.classList.remove("is-visible");
});

closeUsbRemovedBtn.addEventListener("click", () => {
  usbRemovedModal.classList.remove("is-visible");
});

closeWrongPasswordBtn.addEventListener("click", hideAlert);

// Выбор локальной папки на ПК и привязка её к папке на флешке
async function initializeFolder(event) {
  hideAlert();
  showStatus("Проверяем содержимое папки…");
  const button = event.currentTarget;
  button.disabled = true;

  try {
    const info = await window.go.main.App.SelectAndLockFolder();
    applyFolderLinkInfo(info);
    showStatus("Папка согласована. Исходный снимок сохранён на этом ПК.");
  } catch (err) {
    hideStatus();
    const msg = String(err);
    if (!msg.includes("отменён")) {
      showAlert("Не удалось привязать папку", msg);
    }
  } finally {
    button.disabled = false;
  }
}
selectFolderBtn.addEventListener("click", initializeFolder);
initBaseBtn.addEventListener("click", initializeFolder);

// 1. Создание мастер-пароля на новой флешке
setupPasswordForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  setInlineError(setupError, "");
  hideAlert();

  const pass1 = newPasswordInput.value;
  const pass2 = confirmPasswordInput.value;

  if (!pass1 || !pass1.trim()) {
    setInlineError(setupError, "Пароль не может быть пустым.");
    return;
  }
  if (pass1 !== pass2) {
    setInlineError(setupError, "Пароли не совпадают.");
    return;
  }

  try {
    await window.go.main.App.InitVaultPassword(pass1);
    newPasswordInput.value = "";
    confirmPasswordInput.value = "";
    showStatus("Мастер-пароль задан. Теперь выберите папку на ПК для отслеживания.");
  } catch (err) {
    setInlineError(setupError, String(err));
  }
});

// 2. Ввод мастер-пароля на незнакомом ПК
unlockPasswordForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  setInlineError(unlockError, "");
  hideAlert();

  const pass = unlockPasswordInput.value;
  if (!pass || !pass.trim()) {
    setInlineError(unlockError, "Введите мастер-пароль.");
    return;
  }

  try {
    await window.go.main.App.AuthorizeCurrentPC(pass);
    unlockPasswordInput.value = "";
    showStatus("ПК успешно авторизован и сохранён на флешке.");
  } catch (err) {
    const msg = String(err);
    setInlineError(unlockError, msg);
    showAlert("Неверный мастер-пароль", msg);
  }
});

// 3. Предпросмотр и применение одноразового плана.
let previewPlanID = "";

function setPreviewPlan(id) {
  previewPlanID = id;
  applySyncBtn.hidden = !id;
  applySyncBtn.disabled = !id;
}

const conflictReasons = {
  both_created: "На ПК и USB созданы разные файлы с одним именем.",
  both_modified: "Файл изменён и на ПК, и на USB.",
  delete_modify: "С одной стороны файл удалён, с другой — изменён.",
  file_directory: "Часть пути одновременно нужна как файл и как папка.",
};

function addPreviewGroup(title, entries, tone) {
  if (!entries.length) return;
  const group = document.createElement("section");
  group.className = "preview-group";
  group.dataset.tone = tone;
  const heading = document.createElement("h3");
  heading.textContent = title;
  const count = document.createElement("span");
  count.textContent = entries.length;
  heading.appendChild(count);

  const list = document.createElement("ul");
  const more = document.createElement("button");
  more.type = "button";
  more.className = "btn-ghost";
  let shown = 0;
  function showNext() {
    const end = Math.min(shown + 100, entries.length);
    for (; shown < end; shown++) {
      const { path, kind } = entries[shown];
      const row = document.createElement("li");
      row.textContent = path;
      if (kind) {
        const reason = document.createElement("p");
        reason.textContent = conflictReasons[kind] || "Конфликт версий.";
        row.appendChild(reason);
      }
      list.appendChild(row);
    }
    more.hidden = shown === entries.length;
    more.textContent = `Показать ещё ${Math.min(100, entries.length - shown)}`;
  }
  more.addEventListener("click", showNext);
  showNext();
  group.append(heading, list, more);
  previewGroups.appendChild(group);
}

function renderPreview({ plan_id, base_revision, remote_revision, metadata_only, plan }) {
  const { operations, conflicts } = plan;
  previewRevisions.textContent = `База ПК · ${base_revision}　/　Ревизия USB · ${remote_revision}` +
      (metadata_only ? "　/　На USB только снимок" : "");
  if (conflicts.length) {
    previewMessage.textContent = "Сначала устраните конфликты и повторите проверку. План переноса пока недоступен.";
    previewMessage.dataset.tone = "warning";
    addPreviewGroup("Конфликты", conflicts, "warning");
    return;
  }
  if (!operations.length) {
    previewMessage.textContent = "Изменений нет. Папка совпадает со снимком на USB.";
    previewMessage.dataset.tone = "success";
    return;
  }
  previewMessage.textContent = `Всего операций — ${operations.length}`;
  const groups = [
    ["upload", "Отправить на USB", "upload"],
    ["download", "Получить с USB", "success"],
    ["delete_local", "Удалить с ПК", "danger"],
    ["delete_remote", metadata_only ? "Удалить из снимка USB" : "Удалить с USB", "danger"],
  ];
  for (const [action, title, tone] of groups) {
    addPreviewGroup(title, operations.filter(item => item.action === action), tone);
  }
  if (metadata_only) {
    previewNote.textContent = "Для применения нужна полная копия на USB.";
  } else if (!plan_id) {
    previewNote.textContent = "Нет идентификатора плана. Повторите проверку.";
  } else {
    const deletions = operations.filter(op =>
        op.action === "delete_local" || op.action === "delete_remote").length;
    if (deletions) {
      previewNote.textContent = `К удалению — ${deletions}`;
      previewNote.dataset.tone = "warning";
    }
    setPreviewPlan(plan_id);
  }
}

previewBtn.addEventListener("click", async () => {
  if (previewBtn.disabled) return;
  hideAlert();
  hideStatus();
  syncBusy = true;
  updateSyncButtons();
  previewBtn.textContent = "Проверяем изменения…";
  setPreviewPlan("");
  previewTitle.textContent = "План синхронизации";
  previewTitle.dataset.tone = "";
  previewNote.textContent = "";
  previewNote.dataset.tone = "";
  previewRevisions.textContent = "";
  previewGroups.replaceChildren();
  previewMessage.dataset.tone = "";
  previewMessage.textContent = "Сверяем файлы на ПК со снимком на USB…";
  syncPreview.showModal();
  try {
    const preview = await window.go.main.App.PrepareSync();
    if (syncPreview.open) renderPreview(preview);
  } catch (err) {
    if (syncPreview.open) {
      previewMessage.dataset.tone = "danger";
      previewMessage.textContent = `Не удалось проверить изменения. ${err}`;
    }
  } finally {
    previewBtn.textContent = "Проверить изменения";
    syncBusy = false;
    updateSyncButtons();
  }
});

syncPreview.addEventListener("cancel", event => {
  if (closePreviewBtn.disabled) event.preventDefault();
});

applySyncBtn.addEventListener("click", async () => {
  if (!syncPreview.open || syncBusy || !previewPlanID) return;
  const planID = previewPlanID;
  setPreviewPlan("");
  syncBusy = true;
  updateSyncButtons();
  closePreviewBtn.disabled = true;
  previewMessage.textContent = "Применяем изменения…";
  previewNote.textContent = "Не отключайте USB до завершения синхронизации.";
  previewNote.dataset.tone = "warning";
  try {
    const stats = await window.go.main.App.ApplySync(planID);
    if (!syncPreview.open) return;
    previewTitle.textContent = "Синхронизация завершена";
    previewTitle.dataset.tone = "success";
    previewMessage.textContent = `Создано — ${stats.created} · Обновлено — ${stats.updated} · Удалено — ${stats.deleted}`;
    previewNote.textContent = "";
  } catch (err) {
    if (!syncPreview.open) return;
    previewTitle.textContent = "Синхронизация не завершена";
    previewTitle.dataset.tone = "danger";
    previewMessage.textContent = String(err);
    previewNote.textContent = "Уже выполненные операции не отменяются.";
  } finally {
    previewGroups.replaceChildren();
    previewRevisions.textContent = "";
    closePreviewBtn.disabled = false;
    if (syncPreview.open) closePreviewBtn.focus();
    syncBusy = false;
    updateSyncButtons();
  }
});

// 4. Односторонняя синхронизация
async function runSyncAction(actionFn, titlePrefix) {
  hideAlert();
  hideStatus();
  syncBusy = true;
  updateSyncButtons();
  try {
    const stats = await actionFn();
    await syncFolderLinkState();
    if (stats && typeof stats === "object") {
      showStatus(
          `${titlePrefix}: создано ${stats.created}, обновлено ${stats.updated}, перенесено ${stats.moved}, удалено ${stats.deleted} (без изменений: ${stats.skipped}).`
      );
    } else {
      showStatus(`${titlePrefix}: операция завершена.`);
    }
  } catch (err) {
    showAlert("Ошибка операции", String(err));
  } finally {
    syncBusy = false;
    updateSyncButtons();
  }
}

pushDataBtn.addEventListener("click", () => {
  runSyncAction(
      () => window.go.main.App.PushData(),
      "Данные залиты на флешку"
  );
});

pullDataBtn.addEventListener("click", () => {
  runSyncAction(
      () => window.go.main.App.PullData(),
      "Данные получены с флешки"
  );
});


async function initWailsBindings() {
  if (window.runtime && typeof window.runtime.EventsOn === "function") {
    window.runtime.EventsOn("usb:auth_status", (state) => {
      applyAuthState(state);
    });
  }

  if (
      window.go &&
      window.go.main &&
      window.go.main.App &&
      typeof window.go.main.App.GetUSBAuthState === "function"
  ) {
    try {
      const initialState = await window.go.main.App.GetUSBAuthState();
      await applyAuthState(initialState);
    } catch (err) {
      showAlert("Ошибка инициализации", String(err));
    }
  }
}

document.addEventListener("DOMContentLoaded", initWailsBindings);


