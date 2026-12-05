// App de computador (Windows) da Natália Modas.
// Abre o mesmo app do celular e do site dentro do Edge WebView2, que já vem no Windows 10/11,
// e dá a ele o que só o computador tem: salvar arquivos, backup automático e ler o banco do programa antigo.
using System;
using System.Diagnostics;
using System.Drawing;
using System.IO;
using System.Linq;
using System.Text;
using System.Threading.Tasks;
using System.Windows.Forms;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace NataliaModas
{
    static class Programa
    {
        [STAThread]
        static void Main()
        {
            using (var unico = new System.Threading.Mutex(true, "NataliaModas-app-unico", out bool primeiro))
            {
                if (!primeiro)
                {
                    MessageBox.Show("O Natália Modas já está aberto.", "Natália Modas", MessageBoxButtons.OK, MessageBoxIcon.Information);
                    return;
                }
                Application.EnableVisualStyles();
                Application.SetCompatibleTextRenderingDefault(false);
                Application.Run(new Janela());
            }
        }
    }

    sealed class Janela : Form
    {
        const string Host = "loja.natalia.test";
        const char Sep = '\u0001';
        readonly WebView2 web = new WebView2 { Dock = DockStyle.Fill, DefaultBackgroundColor = Color.FromArgb(0xfd, 0xf7, 0xf6) };

        static string PastaDados => Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "NataliaModas");
        static string PastaBackups
        {
            get
            {
                var p = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.MyDocuments), "Natalia Modas", "backups");
                Directory.CreateDirectory(p);
                return p;
            }
        }

        // Cria window.Desktop antes do app carregar. As chamadas viram mensagens "id␁operação␁nome␁texto".
        const string Ponte = @"(()=>{const w=window.chrome&&chrome.webview;if(!w)return;let n=0;const p=new Map();
w.addEventListener('message',e=>{const m=e.data;const f=p.get(m.id);if(f){p.delete(m.id);f(m.r)}});
const c=(op,nome='',texto='')=>new Promise(r=>{const id=++n;p.set(id,r);w.postMessage([id,op,nome,texto].join('\u0001'))});
window.Desktop={salvar:(nome,texto)=>c('salvar',nome,texto),backupAuto:(nome,texto)=>{w.postMessage([0,'backupAuto',nome,texto].join('\u0001'))},
abrirBackups:()=>c('abrirBackups'),bancoAntigo:async()=>{const b=await c('bancoAntigo');if(!b)return null;const s=atob(b),a=new Uint8Array(s.length);for(let i=0;i<s.length;i++)a[i]=s.charCodeAt(i);return a}};})();";

        public Janela()
        {
            Text = "Natália Modas";
            try { Icon = Icon.ExtractAssociatedIcon(Application.ExecutablePath); } catch { }
            MinimumSize = new Size(420, 560);
            Size = new Size(1280, 840);
            StartPosition = FormStartPosition.CenterScreen;
            WindowState = FormWindowState.Maximized;
            BackColor = Color.FromArgb(0xfd, 0xf7, 0xf6);
            Controls.Add(web);
            Load += async (s, e) => await Iniciar();
        }

        async Task Iniciar()
        {
            CoreWebView2Environment amb;
            try
            {
                Directory.CreateDirectory(PastaDados);
                amb = await CoreWebView2Environment.CreateAsync(null, Path.Combine(PastaDados, "WebView2"));
                await web.EnsureCoreWebView2Async(amb);
            }
            catch (WebView2RuntimeNotFoundException)
            {
                if (MessageBox.Show("Falta um componente gratuito da Microsoft (WebView2) neste computador.\n\nClique em OK para baixar, instale e abra o Natália Modas de novo.",
                        "Natália Modas", MessageBoxButtons.OKCancel, MessageBoxIcon.Information) == DialogResult.OK)
                    Externo("https://go.microsoft.com/fwlink/p/?LinkId=2124703");
                Close();
                return;
            }
            catch (Exception ex)
            {
                MessageBox.Show("Não foi possível abrir o app:\n" + ex.Message, "Natália Modas", MessageBoxButtons.OK, MessageBoxIcon.Error);
                Close();
                return;
            }

            var core = web.CoreWebView2;
            var pastaWeb = Path.Combine(AppDomain.CurrentDomain.BaseDirectory, "web");
            core.SetVirtualHostNameToFolderMapping(Host, pastaWeb, CoreWebView2HostResourceAccessKind.Allow);
            core.Settings.AreDevToolsEnabled = false;
            core.Settings.IsStatusBarEnabled = false;
            core.Settings.AreDefaultContextMenusEnabled = true;
            core.Settings.IsGeneralAutofillEnabled = false;
            core.Settings.IsPasswordAutosaveEnabled = false;
            await core.AddScriptToExecuteOnDocumentCreatedAsync(Ponte);

            core.NewWindowRequested += (s, e) => { e.Handled = true; Externo(e.Uri); };
            core.NavigationStarting += (s, e) =>
            {
                if (Uri.TryCreate(e.Uri, UriKind.Absolute, out var u) && u.Host != Host) { e.Cancel = true; Externo(e.Uri); }
            };
            core.WebMessageReceived += Mensagem;
            core.Navigate("https://" + Host + "/index.html");
        }

        static void Externo(string url)
        {
            if (url == null || !(url.StartsWith("https://") || url.StartsWith("http://") || url.StartsWith("mailto:"))) return;
            try { Process.Start(new ProcessStartInfo(url) { UseShellExecute = true }); } catch { }
        }

        void Responder(string id, string jsonValor)
        {
            if (id == "0") return;
            web.CoreWebView2.PostWebMessageAsJson("{\"id\":" + int.Parse(id) + ",\"r\":" + jsonValor + "}");
        }

        void Mensagem(object sender, CoreWebView2WebMessageReceivedEventArgs e)
        {
            string msg;
            try { msg = e.TryGetWebMessageAsString(); } catch { return; }
            var p = msg.Split(new[] { Sep }, 4);
            if (p.Length < 4) return;
            string id = p[0], op = p[1], nome = p[2], texto = p[3];
            try
            {
                switch (op)
                {
                    case "salvar": Responder(id, Salvar(nome, texto) ? "true" : "false"); break;
                    case "backupAuto": BackupAuto(nome, texto); break;
                    case "abrirBackups": Process.Start(new ProcessStartInfo(PastaBackups) { UseShellExecute = true }); Responder(id, "true"); break;
                    case "bancoAntigo":
                        var b = BancoAntigo();
                        Responder(id, b == null ? "null" : "\"" + Convert.ToBase64String(b) + "\"");
                        break;
                }
            }
            catch (Exception ex)
            {
                if (op != "backupAuto") MessageBox.Show(this, "Não foi possível concluir: " + ex.Message, "Natália Modas", MessageBoxButtons.OK, MessageBoxIcon.Warning);
                Responder(id, "false");
            }
        }

        bool Salvar(string nome, string texto)
        {
            nome = Path.GetFileName(nome);
            var ext = Path.GetExtension(nome).TrimStart('.').ToLowerInvariant();
            using (var d = new SaveFileDialog
            {
                FileName = nome,
                InitialDirectory = Environment.GetFolderPath(Environment.SpecialFolder.MyDocuments),
                Filter = (ext == "csv" ? "Planilha (*.csv)|*.csv" : ext == "json" ? "Backup (*.json)|*.json" : "Arquivo (*." + ext + ")|*." + ext) + "|Todos os arquivos (*.*)|*.*",
                OverwritePrompt = true,
            })
            {
                if (d.ShowDialog(this) != DialogResult.OK) return false;
                File.WriteAllText(d.FileName, texto, new UTF8Encoding(false));
                return true;
            }
        }

        static void BackupAuto(string nome, string texto)
        {
            nome = Path.GetFileName(nome);
            if (!nome.StartsWith("natalia-backup-") || !nome.EndsWith(".json")) return;
            var pasta = PastaBackups;
            var tmp = Path.Combine(pasta, nome + ".tmp");
            File.WriteAllText(tmp, texto, new UTF8Encoding(false));
            var final = Path.Combine(pasta, nome);
            if (File.Exists(final)) File.Delete(final);
            File.Move(tmp, final);
            foreach (var velho in Directory.GetFiles(pasta, "natalia-backup-*.json").OrderByDescending(f => f).Skip(60))
                File.Delete(velho);
        }

        static byte[] BancoAntigo()
        {
            var pastas = new[]
            {
                Environment.GetEnvironmentVariable("GESTAO_DATA_DIR"),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData), "GestaoComercial"),
            };
            foreach (var d in pastas.Where(x => !string.IsNullOrEmpty(x)))
            {
                var f = Path.Combine(d, "gestao.db");
                if (!File.Exists(f)) continue;
                using (var s = new FileStream(f, FileMode.Open, FileAccess.Read, FileShare.ReadWrite | FileShare.Delete))
                using (var m = new MemoryStream())
                {
                    s.CopyTo(m);
                    return m.ToArray();
                }
            }
            return null;
        }
    }
}
