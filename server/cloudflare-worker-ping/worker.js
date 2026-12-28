// VALTIS Custom Cloudflare Worker Ping & Availability Endpoint (v1.3.0)
// Deploy free at https://workers.cloudflare.com (Cloudflare Workers free tier limits apply).
//
// Supported routes:
//   GET/HEAD / , /204 , /generate_204 -> HTTP 204 No Content (fastest honest URLTest, zero body)
//   GET/HEAD /trace                   -> Plain-text key=value trace (colo, loc, ip, ts, actual http/tls)
//   GET/HEAD /health                  -> Minimal JSON status
//   Any other path                    -> HTTP 404 Not Found (catches typos cleanly)
//
// Security notes:
// - Strictly sets Cache-Control: no-store so no CDN or ISP transparent proxy can cache the probe.
// - Never redirects (VALTIS rejects 3xx redirects to defeat ISP captive-portal spoofing).

export default {
  async fetch(request) {
    const url = new URL(request.url);
    const cf = request.cf || {};
    const colo = typeof cf.colo === "string" && /^[A-Z]{3}$/.test(cf.colo) ? cf.colo : "UNKNOWN";
    const country = typeof cf.country === "string" && cf.country ? cf.country : "XX";
    const isHead = request.method === "HEAD";
    const baseHeaders = {
      "Cache-Control": "no-store, no-cache, must-revalidate, max-age=0",
      "Pragma": "no-cache",
      "X-Valtis-Colo": colo,
    };

    if (request.method !== "GET" && !isHead) {
      return new Response(null, { status: 405, headers: baseHeaders });
    }

    const path = url.pathname;
    if (path === "/" || path === "/204" || path === "/generate_204") {
      return new Response(null, {
        status: 204,
        headers: baseHeaders,
      });
    }

    if (path === "/trace") {
      const ip = request.headers.get("CF-Connecting-IP") || "";
      const lines = [
        `colo=${colo}`,
        `loc=${country}`,
        `ip=${ip}`,
        `ts=${Math.floor(Date.now() / 1000)}`,
      ];
      if (typeof cf.httpProtocol === "string" && cf.httpProtocol) {
        lines.push(`http=${cf.httpProtocol}`);
      }
      if (typeof cf.tlsVersion === "string" && cf.tlsVersion) {
        lines.push(`tls=${cf.tlsVersion}`);
      }
      const body = isHead ? null : lines.join("\n") + "\n";
      return new Response(body, {
        status: 200,
        headers: {
          ...baseHeaders,
          "Content-Type": "text/plain; charset=utf-8",
        },
      });
    }

    if (path === "/health") {
      const body = isHead ? null : JSON.stringify({ ok: true, colo, country });
      return new Response(body, {
        status: 200,
        headers: {
          ...baseHeaders,
          "Content-Type": "application/json; charset=utf-8",
        },
      });
    }

    return new Response(isHead ? null : "Not Found", {
      status: 404,
      headers: {
        ...baseHeaders,
        "Content-Type": "text/plain; charset=utf-8",
      },
    });
  },
};
