// Ponte do app de computador: expõe "Android" com as mesmas funções do app do celular.
const { contextBridge, ipcRenderer } = require("electron");

contextBridge.exposeInMainWorld("Android", {
  pc: true,
  salvar: (nome, texto) => ipcRenderer.send("salvar", String(nome), String(texto)),
  abrir: (url) => ipcRenderer.send("abrir", String(url)),
  ativo: (nome) => ipcRenderer.sendSync("ativo", String(nome)),
  backupAuto: (nome, texto) => ipcRenderer.send("backupAuto", String(nome), String(texto)),
  imprimir: () => window.print(),
  tema: (escuro) => ipcRenderer.send("tema", !!escuro),
  // a resposta volta por window.__fx(id, ok, resultado), igual ao Android
  fiscal: (id, op, json) => ipcRenderer.send("fiscal", Number(id), String(op), String(json)),
});
