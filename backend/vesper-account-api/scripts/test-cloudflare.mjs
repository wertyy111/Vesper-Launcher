import dns from "node:dns";
import https from "node:https";

dns.setDefaultResultOrder("ipv4first");

function assert(condition, message) {
  if (!condition) {
    throw new Error(message);
  }
}

async function resolveDoH(hostname) {
  const res = await fetch(`https://1.1.1.1/dns-query?name=${encodeURIComponent(hostname)}&type=A`, {
    headers: { Accept: "application/dns-json" },
  });
  const data = await res.json();
  const ans = (data?.Answer || []).find((a) => a.type === 1 && a.data);
  if (!ans) {
    throw new Error(`DoH resolution failed for ${hostname}`);
  }
  return ans.data;
}

async function fetchJsonWithDoHFallback(urlStr) {
  try {
    const response = await fetch(urlStr);
    return { ok: response.ok, body: await response.json() };
  } catch {
    const u = new URL(urlStr);
    const ip = await resolveDoH(u.hostname);
    return await new Promise((resolve, reject) => {
      const req = https.request(
        {
          host: ip,
          port: 443,
          path: u.pathname + u.search,
          method: "GET",
          servername: u.hostname,
          headers: { Host: u.hostname },
        },
        (res) => {
          let raw = "";
          res.on("data", (chunk) => {
            raw += chunk;
          });
          res.on("end", () => {
            try {
              resolve({ ok: res.statusCode >= 200 && res.statusCode < 300, body: JSON.parse(raw) });
            } catch (err) {
              reject(err);
            }
          });
        }
      );
      req.on("error", reject);
      req.end();
    });
  }
}

async function main() {
  const baseUrl =
    process.env.VESPER_API_BASE_URL ||
    "https://vesper-account-api.vesper-account-api.workers.dev";

  const { ok, body } = await fetchJsonWithDoHFallback(`${baseUrl.replace(/\/+$/, "")}/health`);

  assert(ok, "health status must be ok");
  assert(body.runtime === "cloudflare", "runtime must be cloudflare");
  assert(body.storageMode === "d1", "storage mode must be d1");

  console.log("Cloudflare API checks passed:", baseUrl);
}

main().catch((error) => {
  console.error("Cloudflare API checks failed:", error);
  process.exitCode = 1;
});
