const { contextBridge, ipcRenderer } = require('electron')

contextBridge.exposeInMainWorld('alistenSetup', {
  getSettings: () => ipcRenderer.invoke('get-settings'),
  saveServerUrl: (url) => ipcRenderer.invoke('save-server-url', url),
})
