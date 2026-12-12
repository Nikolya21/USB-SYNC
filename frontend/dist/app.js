const usbStatusDot = document.getElementById("usbStatusDot");
const pcModelChip = document.getElementById("pcModelChip");

const usbInsertedModal = document.getElementById("usbInsertedModal");
const usbInsertedText = document.getElementById("usbInsertedText");
const closeUsbInsertedBtn = document.getElementById("closeUsbInsertedBtn");

const usbRemovedModal = document.getElementById("usbRemovedModal");
const usbRemovedText = document.getElementById("usbRemovedText");
const folderNotice = document.getElementById("folderNotice");
const recoverBtn = document.getElementById("recoverBtn");
const linkBadge = document.getElementById("linkBadge");
const progressBar = document.getElementById("progressBar");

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
const previewRevisions = document.getElementById("previewRevisions");
const previewMessage = document.getElementById("previewMessage");
const previewGroups = document.getElementById("previewGroups");
const metadataOnlyNote = document.getElementById("metadataOnlyNote");
const linkedLocalPath = document.getElementById("linkedLocalPath");
const linkedUsbPath = document.getElementById("linkedUsbPath");

const applyBtn = document.getElementById("applyBtn");
const closePreview = document.getElementById("closePreview");
const confirmRow = document.getElementById("confirmRow");
const confirmDeletes = document.getElementById("confirmDeletes");
const deleteLabel = document.getElementById("deleteLabel");
const previewHint = document.getElementById("previewHint");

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
let applying = false;
let activePlan = null;
let authEpoch = 0;

function updateSyncButtons() {
  const ready = Boolean(linkedFolder?.locked);
  const canPreview = ready && !linkedFolder.needs_base && !linkedFolder.recovery && !linkedFolder.blocked;
  recoverBtn.disabled = syncBusy || !linkedFolder?.recovery;
  progressBar.hidden = !syncBusy;
  previewBtn.classList.toggle("is-hidden", !canPreview);
  previewBtn.disabled = syncBusy || !canPreview;
  applyBtn.disabled = syncBusy || !activePlan || (activePlan.deletes > 0 && !confirmDeletes.checked);
  closePreview.disabled = applying;
}

function applyFolderLinkInfo(info) {
  const isLocked = Boolean(info && info.locked);
  linkedFolder = info;

  folderUnlinkedState.classList.toggle("is-hidden", isLocked);
  folderLinkedState.classList.toggle("is-hidden", !isLocked);

  updateSyncButtons();
  const blocked = info?.blocked || "";
  const recovery = Boolean(info?.recovery);
  const attention = Boolean(blocked) || recovery;
  initBaseBtn.classList.toggle("is-hidden", !info?.needs_base || attention);
  metadataOnlyNote.classList.toggle("is-hidden", !info?.metadata_only || attention || info.needs_base);
  recoverBtn.classList.toggle("is-hidden", !recovery);
  linkBadge.textContent = attention ? "Проверка" : info?.first_download ? "Первая загрузка" : info?.needs_base ? "Нет снимка" : "Подключено";
  const tip = recovery ? "Запись прервалась. Закройте открытые файлы. Программа проверит копии и вернёт исходное состояние или завершит очистку после успешной записи."
    : blocked || (info?.first_download ? "На флешке уже есть файлы. Первый план только загрузит их на этот компьютер." : "");
  folderNotice.classList.toggle("is-hidden", !tip);
  folderNotice.textContent = tip;
  folderNotice.dataset.tone = attention ? "warning" : "";

  if (isLocked) {
    linkedLocalPath.textContent = info.local_path || "—";
    const meta = registeredPcsList.querySelector(".pc-item--current .pc-item__meta");
    if (meta) meta.textContent = "Рабочая папка выбрана";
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
      const epoch = authEpoch;
      const info = await window.go.main.App.GetFolderLinkInfo();
      if (epoch === authEpoch) applyFolderLinkInfo(info);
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
    name.title = name.textContent;
    header.appendChild(name);

    if (pc.is_current) {
      const badge = document.createElement("span");
      badge.className = "pc-item__badge";
      badge.textContent = "Этот ПК";
      header.appendChild(badge);
    }

    const folderMeta = document.createElement("div");
    folderMeta.className = "pc-item__meta";
    folderMeta.textContent = pc.is_current ? (pc.folder_path ? "Рабочая папка выбрана" : "Выберите папку") : "Зарегистрирован";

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

  authEpoch++;
  hideStatus();
  setupPasswordForm.reset();
  unlockPasswordForm.reset();
  setInlineError(unlockError, "");
  setInlineError(setupError, "");
  dismissPreview();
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
  usbInsertedModal.classList.toggle("is-visible", state.status === "uninitialized" || state.status === "password_required");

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
    driveRootBadge.textContent = "USB  " + (state.drive_root || "");
    const count = Array.isArray(state.registered_pcs) ? state.registered_pcs.length : 0;
    authorizedPcDesc.textContent = count;
    renderRegisteredPCs(state.registered_pcs);
    const epoch = authEpoch;
    await syncFolderLinkState();
    if (epoch === authEpoch) authorizedVaultCard.classList.remove("is-hidden");
    return;
  }

  if (state.status === "error") {
    showAlert("Ошибка проверки флешки", state.error || "Файл контейнера повреждён.");
  }
}

closeUsbInsertedBtn.addEventListener("click", () => {
  usbInsertedModal.classList.remove("is-visible");
});

closeWrongPasswordBtn.addEventListener("click", hideAlert);

// Выбор локальной папки на ПК и привязка её к папке на флешке
async function initializeFolder(event) {
  hideAlert();
  showStatus("Проверяем содержимое папки…");
  const epoch = authEpoch;
  const button = event.currentTarget;
  button.disabled = true;

  try {
    const info = await window.go.main.App.SelectAndLockFolder();
    if (epoch !== authEpoch) return;
    applyFolderLinkInfo(info);
    showStatus("Папка выбрана. Проверьте изменения перед переносом файлов.");
  } catch (err) {
    if (epoch !== authEpoch) return;
    hideStatus();
    const msg = String(err);
    if (!msg.includes("отменён")) {
      showAlert("Не удалось привязать папку", msg);
    }
  } finally {
    button.disabled = false;
  }
}
recoverBtn.addEventListener("click", async () => {
  if (syncBusy || !linkedFolder?.recovery) return;
  const epoch = authEpoch;
  hideAlert();
  syncBusy = true;
  updateSyncButtons();
  showStatus("Проверяем журнал и резервные копии…");
  try {
    await window.go.main.App.RecoverSync();
    if (epoch !== authEpoch) return;
    await syncFolderLinkState();
    if (epoch === authEpoch) showStatus("Восстановление завершено. Проверьте изменения заново.");
  } catch (error) {
    if (epoch !== authEpoch) return;
    hideStatus();
    showAlert("Требуется ручная проверка", String(error) + " Не удаляйте резервные копии.");
  } finally {
    syncBusy = false;
    updateSyncButtons();
  }
});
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
    setInlineError(unlockError, String(err));
  }
});

// 3. Просмотр и применение одного подготовленного плана.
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

function formatBytes(bytes) {
  const units = ["Б", "КиБ", "МиБ", "ГиБ", "ТиБ"];
  let unit = 0;
  while (bytes >= 1024 && unit < units.length - 1) {
    bytes /= 1024;
    unit++;
  }
  return `${bytes.toLocaleString("ru-RU", { maximumFractionDigits: 1 })} ${units[unit]}`;
}

function renderPreview(preview) {
  const { base_revision, remote_revision, metadata_only, plan } = preview;
  const { operations, conflicts } = plan;
  previewRevisions.textContent = `База ПК · ${base_revision}　/　Ревизия USB ${remote_revision}` +
      (metadata_only ? "　/　На USB только снимок" : "");
  if (conflicts.length) {
    previewMessage.textContent = "Сохраните свою версию под другим именем. Для исходного пути восстановите состояние с USB и повторите проверку. Изменения пока не применены.";
    previewMessage.dataset.tone = "warning";
    addPreviewGroup("Конфликты", conflicts, "warning");
    return;
  }
  if (!preview.plan_id) {
    previewMessage.textContent = "Изменений нет. Локальная папка и флешка совпадают.";
    previewMessage.dataset.tone = "success";
    return;
  }
  activePlan = preview;
  applyBtn.classList.remove("is-hidden");
  applyBtn.textContent = metadata_only ? "Создать копию" : preview.first_download ? "Получить файлы" : operations.length ? "Применить" : "Обновить базу";
  if (preview.deletes > 0) {
    deleteLabel.textContent = `Подтверждаю удаление указанных объектов (${preview.deletes})`;
    confirmRow.classList.remove("is-hidden");
  }
  previewHint.textContent = preview.publish
    ? `Новая ревизия USB · ${remote_revision + 1}`
    : "Без записи на USB";
  const totals = `Операций — ${operations.length} · Передача — ${formatBytes(preview.bytes)}`;
  previewMessage.textContent = metadata_only ? `Первая полная копия. ${totals}`
    : operations.length ? totals : "Содержимое совпадает. Можно обновить локальную базу без копирования.";
  const groups = [
    ["upload", "Отправить на USB", "upload"],
    ["download", "Получить с USB", "success"],
    ["delete_local", "Удалить с ПК", "danger"],
    ["delete_remote", metadata_only ? "Удалить из снимка USB" : "Удалить с USB", "danger"],
  ];
  const directories = new Set(preview.directories);
  const items = operations.map(item => directories.has(item.path) ? {...item, path: item.path + "/"} : item);
  for (const [action, title, tone] of groups) {
    addPreviewGroup(title, items.filter(item => item.action === action), tone);
  }
}

function discard(id) {
  if (id) window.go.main.App.DiscardSync(id).catch(() => {});
}

function dismissPreview() {
  discard(activePlan?.plan_id);
  activePlan = null;
  confirmDeletes.checked = false;
  confirmRow.classList.add("is-hidden");
  applyBtn.classList.add("is-hidden");
  if (syncPreview.open) syncPreview.close();
  updateSyncButtons();
}

confirmDeletes.addEventListener("change", updateSyncButtons);
closePreview.addEventListener("click", dismissPreview);
syncPreview.addEventListener("cancel", event => {
  event.preventDefault();
  if (!applying) dismissPreview();
});

previewBtn.addEventListener("click", async () => {
  if (previewBtn.disabled) return;
  const epoch = authEpoch;
  hideAlert();
  hideStatus();
  syncBusy = true;
  updateSyncButtons();
  previewBtn.textContent = "Проверяем изменения…";
  previewRevisions.textContent = "";
  previewGroups.replaceChildren();
  previewMessage.dataset.tone = "";
  previewMessage.textContent = "Сверяем файлы на ПК и USB…";
  previewHint.textContent = "Файлы не изменены";
  syncPreview.showModal();
  try {
    const preview = await window.go.main.App.PrepareSync();
    if (syncPreview.open && epoch === authEpoch) renderPreview(preview);
    else discard(preview.plan_id);
  } catch (err) {
    if (syncPreview.open && epoch === authEpoch) {
      previewMessage.dataset.tone = "danger";
      previewMessage.textContent = `Не удалось проверить изменения. ${err}`;
    }
  } finally {
    previewBtn.textContent = "Проверить изменения";
    syncBusy = false;
    updateSyncButtons();
  }
});

applyBtn.addEventListener("click", async () => {
  if (!activePlan || syncBusy || applyBtn.disabled) return;
  const epoch = authEpoch;
  const id = activePlan.plan_id;
  const confirmed = confirmDeletes.checked;
  activePlan = null;
  syncBusy = true;
  applying = true;
  updateSyncButtons();
  confirmRow.classList.add("is-hidden");
  applyBtn.classList.add("is-hidden");
  previewHint.textContent = "Не отключайте накопитель";
  previewMessage.textContent = "Проверяем копии и применяем изменения…";
  try {
    const result = await window.go.main.App.ApplySync(id, confirmed);
    if (epoch !== authEpoch) return;
    dismissPreview();
    showStatus(`Синхронизация завершена. Ревизия USB ${result.revision} · Операций ${result.operations} · Передано ${formatBytes(result.bytes)}`);
    if (result.warning) showAlert("Проверьте временные файлы", result.warning);
    await syncFolderLinkState();
  } catch (err) {
    if (epoch !== authEpoch) return;
    previewMessage.dataset.tone = "danger";
    previewMessage.textContent = `Не удалось завершить синхронизацию. ${err}`;
    previewHint.textContent = "Закройте окно и проверьте состояние папок";
    await syncFolderLinkState();
  } finally {
    syncBusy = false;
    applying = false;
    updateSyncButtons();
  }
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
      const epoch = authEpoch;
      const initialState = await window.go.main.App.GetUSBAuthState();
      if (epoch === authEpoch) await applyAuthState(initialState);
    } catch (err) {
      showAlert("Ошибка инициализации", String(err));
    }
  }
}

document.addEventListener("DOMContentLoaded", initWailsBindings);


