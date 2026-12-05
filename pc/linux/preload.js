const { contextBridge, ipcRenderer } = require("electron");
contextBridge.exposeInMainWorld("Desktop", {
  salvar: (nome, texto) => ipcRenderer.invoke("salvar", nome, texto),
  backupAuto: (nome, texto) => ipcRenderer.send("backupAuto", nome, texto),
  abrirBackups: () => ipcRenderer.invoke("abrirBackups"),
  bancoAntigo: () => ipcRenderer.invoke("bancoAntigo"),
});
