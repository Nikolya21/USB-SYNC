const usbInsertedModal = document.getElementById("usbInsertedModal");
const usbInsertedText = document.getElementById("usbInsertedText");
const closeUsbInsertedBtn = document.getElementById("closeUsbInsertedBtn");

const usbRemovedModal = document.getElementById("usbRemovedModal");
const usbRemovedText = document.getElementById("usbRemovedText");
const closeUsbRemovedBtn = document.getElementById("closeUsbRemovedBtn");

const wrongPasswordAlert = document.getElementById("wrongPasswordAlert");
const wrongPasswordText = document.getElementById("wrongPasswordText");
const closeWrongPasswordBtn = document.getElementById("closeWrongPasswordBtn");

const setupPasswordModal = document.getElementById("setupPasswordModal");
const setupPasswordForm = document.getElementById("setupPasswordForm");
const newPasswordInput = document.getElementById("newPasswordInput");
const confirmPasswordInput = document.getElementById("confirmPasswordInput");
const setupError = document.getElementById("setupError");
const statusBox = document.getElementById("statusBox");

function showUSBInserted(drivePath) {
  usbRemovedModal.classList.remove("is-visible");
  usbInsertedText.textContent = drivePath
    ? `USB-накопитель (${drivePath}) подключён. Выполняется проверка контейнера...`
    : "USB-накопитель подключён. Выполняется проверка контейнера...";
  usbInsertedModal.classList.add("is-visible");
}

function hideUSBInserted() {
  usbInsertedModal.classList.remove("is-visible");
}

function showUSBRemoved(message) {
  usbInsertedModal.classList.remove("is-visible");
  wrongPasswordAlert.classList.remove("is-visible");
  setSetupModalVisible(false);
  usbRemovedText.textContent =
    message || "USB-накопитель отключён. Действия с хранилищем приостановлены.";
  usbRemovedModal.classList.add("is-visible");
}

function hideUSBRemoved() {
  usbRemovedModal.classList.remove("is-visible");
}

function showWrongPassword(message) {
  if (message) {
    wrongPasswordText.textContent = message;
  }
  wrongPasswordAlert.classList.add("is-visible");
}

function hideWrongPassword() {
  wrongPasswordAlert.classList.remove("is-visible");
}

function setSetupModalVisible(visible) {
  setupPasswordModal.classList.toggle("is-hidden", !visible);
}

function showStatus(text) {
  statusBox.textContent = text;
  statusBox.classList.add("is-visible");
}

function showSetupError(msg) {
  setupError.textContent = msg;
  setupError.classList.add("is-visible");
}

function clearSetupError() {
  setupError.textContent = "";
  setupError.classList.remove("is-visible");
}

closeUsbInsertedBtn.addEventListener("click", hideUSBInserted);
closeUsbRemovedBtn.addEventListener("click", hideUSBRemoved);
closeWrongPasswordBtn.addEventListener("click", hideWrongPassword);

setupPasswordForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  clearSetupError();
  hideWrongPassword();

  const pass1 = newPasswordInput.value;
  const pass2 = confirmPasswordInput.value;

  if (!pass1) {
    showSetupError("Пароль не может быть пустым.");
    return;
  }
  if (pass1 !== pass2) {
    showSetupError("Пароли не совпадают.");
    return;
  }

  try {
    if (
      window.go &&
      window.go.main &&
      typeof window.go.main.App.InitVaultPassword === "function"
    ) {
      await window.go.main.App.InitVaultPassword(pass1);
    }

    newPasswordInput.value = "";
    confirmPasswordInput.value = "";
    setSetupModalVisible(false);
    showStatus("Пароль задан и контейнер на флешке создан.");
  } catch (err) {
    showSetupError(String(err || "Не удалось сохранить пароль."));
  }
});

// Демо-кнопки для быстрой проверки состояний
document.getElementById("demoUsbInsertedBtn").addEventListener("click", () => {
  showUSBInserted("E:\\");
});

document.getElementById("demoUsbRemovedBtn").addEventListener("click", () => {
  showUSBRemoved();
});

document.getElementById("demoWrongPassBtn").addEventListener("click", () => {
  showWrongPassword();
});

document.getElementById("demoSetupModalBtn").addEventListener("click", () => {
  statusBox.classList.remove("is-visible");
  hideUSBRemoved();
  setSetupModalVisible(true);
});

window.vaultUI = {
  showUSBInserted,
  hideUSBInserted,
  showUSBRemoved,
  hideUSBRemoved,
  showWrongPassword,
  hideWrongPassword,
  setSetupModalVisible,
  showStatus,
};