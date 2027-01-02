import { describe, expect, it } from "vitest";
import { buildEmbed, examples } from "./embeddings";

const EXPECTED_KINDS = [
  "canva",
  "slides",
  "youtube",
  "vimeo",
  "looker",
  "tableau",
  "powerbi",
  "notion",
  "postermywall",
  "adobe",
  "traffic",
  "tiktok",
  "instagram",
  "facebook",
  "monday",
] as const;

describe("examples catalog", () => {
  it("contains exact valid illustrative examples for every supported kind", () => {
    expect(Object.keys(examples).sort()).toEqual([...EXPECTED_KINDS].sort());

    for (const kind of EXPECTED_KINDS) {
      const sample = examples[kind];
      expect(typeof sample).toBe("string");
      expect(sample?.length).toBeGreaterThan(0);

      const built = buildEmbed(kind, sample ?? "", 30);
      const parsed = new URL(built);
      expect(parsed.protocol).toBe("https:");
      expect(parsed.username).toBe("");
      expect(parsed.password).toBe("");
      expect(parsed.port).toBe("");
    }
  });
});

describe("global input validation and security boundaries", () => {
  it("rejects unknown, empty, uppercase, or padded kind identifiers with no fallback", () => {
    const validUrl = examples["youtube"] ?? "";
    expect(() => buildEmbed("", validUrl, 30)).toThrow(Error);
    expect(() => buildEmbed("generic", validUrl, 30)).toThrow(Error);
    expect(() => buildEmbed("YOUTUBE", validUrl, 30)).toThrow(Error);
    expect(() => buildEmbed(" youtube ", validUrl, 30)).toThrow(Error);
    expect(() => buildEmbed("toString", validUrl, 30)).toThrow(Error);
    expect(() => buildEmbed("__proto__", validUrl, 30)).toThrow(Error);
  });

  it("enforces bounded integer seconds", () => {
    const url = examples["vimeo"] ?? "";
    expect(() => buildEmbed("vimeo", url, 0)).toThrow(Error);
    expect(() => buildEmbed("vimeo", url, -10)).toThrow(Error);
    expect(() => buildEmbed("vimeo", url, 86_401)).toThrow(Error);
    expect(() => buildEmbed("vimeo", url, 10.5)).toThrow(Error);
    expect(() => buildEmbed("vimeo", url, Number.NaN)).toThrow(Error);
    expect(() => buildEmbed("vimeo", url, Number.POSITIVE_INFINITY)).toThrow(Error);
    expect(() => buildEmbed("vimeo", url, Number.NEGATIVE_INFINITY)).toThrow(Error);

    expect(buildEmbed("vimeo", url, 1)).toContain("https://player.vimeo.com/video/");
    expect(buildEmbed("vimeo", url, 86_400)).toContain("https://player.vimeo.com/video/");
  });

  it("rejects non-HTTPS protocols, credentials, nonstandard ports, backslashes, and control characters", () => {
    expect(() =>
      buildEmbed("canva", "http://www.canva.com/design/DAGDemoDesign01/view", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("canva", "javascript:alert(1)", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("canva", "data:text/html,<h1>x</h1>", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "canva",
        "https://user:pass@www.canva.com/design/DAGDemoDesign01/view",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "canva",
        "https://@www.canva.com/design/DAGDemoDesign01/view",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "canva",
        "https://www.canva.com:8443/design/DAGDemoDesign01/view",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "canva",
        "https://www.canva.com:80/design/DAGDemoDesign01/view",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "canva",
        "https://www.canva.com\\design\\DAGDemoDesign01\\view",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "canva",
        "https://www.canva.com/design/DAGDemoDesign01/view\u0000",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "canva",
        "https://www.canva.com/design/DAGDemoDesign01/view#access_token=abc",
        30,
      ),
    ).toThrow(Error);
  });

  it("rejects subdomain spoofing, trailing dots, path traversal, and sensitive or duplicate parameters", () => {
    expect(() =>
      buildEmbed("youtube", "https://youtube.com.evil.example/watch?v=DemoVideo01", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("youtube", "https://www.youtube.com./watch?v=DemoVideo01", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("canva", "https://www.canva.com/design/../design/DAGDemoDesign01/view", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("canva", "https://www.canva.com/design/%2e%2e/DAGDemoDesign01/view", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("canva", "https://www.canva.com/design/DAGDemoDesign01%2fedit/view", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("youtube", "https://www.youtube.com/watch?v=DemoVideo01&v=OtherVid002", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("youtube", "https://www.youtube.com/watch?v=DemoVideo01&token=abc", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("youtube", "https://www.youtube.com/watch?v=DemoVideo01&unknown=1", 30),
    ).toThrow(Error);
  });
});

describe("provider embed builders", () => {
  it("builds Canva public design view embeds and rejects edit links", () => {
    expect(
      buildEmbed(
        "canva",
        "https://canva.com/design/DAGDemoDesign01/view",
        20,
      ),
    ).toBe("https://www.canva.com/design/DAGDemoDesign01/view?embed");

    expect(
      buildEmbed(
        "canva",
        "https://www.canva.com/design/DAGDemoDesign01/PublicViewShare01/view?embed",
        20,
      ),
    ).toBe(
      "https://www.canva.com/design/DAGDemoDesign01/PublicViewShare01/view?embed",
    );

    expect(() =>
      buildEmbed(
        "canva",
        "https://www.canva.com/design/DAGDemoDesign01/PublicViewShare01/edit",
        20,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "canva",
        "https://evil.canva.com/design/DAGDemoDesign01/view",
        20,
      ),
    ).toThrow(Error);
  });

  it("builds Google Slides published embeds with bounded delayms and rejects edit links", () => {
    expect(
      buildEmbed(
        "slides",
        "https://docs.google.com/presentation/d/e/2PACX-1vDemoPublishedDeck0123456789/pub",
        15,
      ),
    ).toBe(
      "https://docs.google.com/presentation/d/e/2PACX-1vDemoPublishedDeck0123456789/embed?start=true&loop=true&delayms=15000",
    );

    expect(
      buildEmbed(
        "slides",
        "https://docs.google.com/presentation/d/e/2PACX-1vDemoPublishedDeck0123456789/embed?start=false&loop=true&delayms=4000&rm=minimal",
        120,
      ),
    ).toBe(
      "https://docs.google.com/presentation/d/e/2PACX-1vDemoPublishedDeck0123456789/embed?start=false&loop=true&delayms=4000&rm=minimal",
    );

    expect(
      buildEmbed(
        "slides",
        "https://docs.google.com/presentation/d/e/2PACX-1vDemoPublishedDeck0123456789/pub",
        600,
      ),
    ).toContain("delayms=60000");

    expect(() =>
      buildEmbed(
        "slides",
        "https://docs.google.com/presentation/d/1AbCdEfGhIjKlMnOpQrStUv/edit",
        15,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "slides",
        "https://docs.google.com/presentation/d/e/2PACX-1vDemoPublishedDeck0123456789/pub?delayms=500",
        15,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "slides",
        "https://docs.google.com/presentation/d/e/2PACX-1vDemoPublishedDeck0123456789/pub?delayms=999999",
        15,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "slides",
        "https://docs.google.com/presentation/d/e/2PACX-1vDemoPublishedDeck0123456789/pub?usp=sharing",
        15,
      ),
    ).toThrow(Error);
  });

  it("builds YouTube privacy-enhanced autoplay muted embeds for all supported URL shapes", () => {
    expect(
      buildEmbed("youtube", "https://youtu.be/DemoVideo01?t=1m30s", 30),
    ).toBe(
      "https://www.youtube-nocookie.com/embed/DemoVideo01?autoplay=1&mute=1&loop=1&playlist=DemoVideo01&playsinline=1&rel=0&start=90",
    );

    expect(
      buildEmbed("youtube", "https://m.youtube.com/live/DemoVideo01", 30),
    ).toBe(
      "https://www.youtube-nocookie.com/embed/DemoVideo01?autoplay=1&mute=1&loop=1&playlist=DemoVideo01&playsinline=1&rel=0",
    );

    expect(
      buildEmbed("youtube", "https://www.youtube.com/shorts/DemoVideo01?start=12", 30),
    ).toBe(
      "https://www.youtube-nocookie.com/embed/DemoVideo01?autoplay=1&mute=1&loop=1&playlist=DemoVideo01&playsinline=1&rel=0&start=12",
    );

    expect(
      buildEmbed(
        "youtube",
        "https://www.youtube.com/playlist?list=PLDemoPlaylist00001",
        30,
      ),
    ).toBe(
      "https://www.youtube-nocookie.com/embed/videoseries?list=PLDemoPlaylist00001&autoplay=1&mute=1&loop=1&playsinline=1&rel=0",
    );

    expect(
      buildEmbed(
        "youtube",
        "https://www.youtube.com/watch?v=DemoVideo01&list=PLDemoPlaylist00001&index=2",
        30,
      ),
    ).toBe(
      "https://www.youtube-nocookie.com/embed/DemoVideo01?autoplay=1&mute=1&loop=1&list=PLDemoPlaylist00001&playsinline=1&rel=0",
    );

    expect(
      buildEmbed(
        "youtube",
        "https://www.youtube-nocookie.com/embed/videoseries?list=PLDemoPlaylist00001",
        30,
      ),
    ).toBe(
      "https://www.youtube-nocookie.com/embed/videoseries?list=PLDemoPlaylist00001&autoplay=1&mute=1&loop=1&playsinline=1&rel=0",
    );

    expect(() =>
      buildEmbed("youtube", "https://studio.youtube.com/video/DemoVideo01/edit", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("youtube", "https://www.youtube.com/watch?v=DemoVideo01&t=25h", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "youtube",
        "https://www.youtube.com/watch?v=DemoVideo01&t=10&start=10",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("youtube", "https://www.youtube.com/@whysignage", 30),
    ).toThrow(Error);
  });

  it("builds Vimeo public player embeds and rejects unlisted hashes or private routes", () => {
    expect(buildEmbed("vimeo", "https://vimeo.com/123456789#t=1m15s", 30)).toBe(
      "https://player.vimeo.com/video/123456789?autoplay=1&muted=1&loop=1&autopause=0&dnt=1#t=75s",
    );

    expect(
      buildEmbed(
        "vimeo",
        "https://www.vimeo.com/channels/staffpicks/123456789?t=45s",
        30,
      ),
    ).toBe(
      "https://player.vimeo.com/video/123456789?autoplay=1&muted=1&loop=1&autopause=0&dnt=1#t=45s",
    );

    expect(
      buildEmbed(
        "vimeo",
        "https://player.vimeo.com/video/123456789?muted=1&dnt=1",
        30,
      ),
    ).toBe(
      "https://player.vimeo.com/video/123456789?autoplay=1&muted=1&loop=1&autopause=0&dnt=1",
    );

    expect(() =>
      buildEmbed("vimeo", "https://vimeo.com/123456789/abcdef1234", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("vimeo", "https://player.vimeo.com/video/123456789?h=abcdef1234", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("vimeo", "https://vimeo.com/manage/videos/123456789", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("vimeo", "https://vimeo.com/123456789#t=999999s", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("vimeo", "https://vimeo.com/123456789#access_token=abc", 30),
    ).toThrow(Error);
  });

  it("builds Looker Studio embeds and rejects edit or account-scoped URLs", () => {
    expect(
      buildEmbed(
        "looker",
        "https://lookerstudio.google.com/reporting/00000000-0000-4000-8000-000000000001",
        30,
      ),
    ).toBe(
      "https://lookerstudio.google.com/embed/reporting/00000000-0000-4000-8000-000000000001",
    );

    expect(
      buildEmbed(
        "looker",
        "https://lookerstudio.google.com/embed/reporting/00000000-0000-4000-8000-000000000001/page/p_kpi",
        30,
      ),
    ).toBe(
      "https://lookerstudio.google.com/embed/reporting/00000000-0000-4000-8000-000000000001/page/p_kpi",
    );

    expect(() =>
      buildEmbed(
        "looker",
        "https://lookerstudio.google.com/reporting/00000000-0000-4000-8000-000000000001/page/edit",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "looker",
        "https://lookerstudio.google.com/u/0/reporting/00000000-0000-4000-8000-000000000001",
        30,
      ),
    ).toThrow(Error);
  });

  it("builds Tableau Public embeds and rejects private server or authoring links", () => {
    expect(
      buildEmbed(
        "tableau",
        "https://public.tableau.com/app/profile/whysignage/viz/DemoWorkbook/MainSheet?:toolbar=top&:tabs=yes&:language=en-US",
        30,
      ),
    ).toBe(
      "https://public.tableau.com/views/DemoWorkbook/MainSheet?:embed=y&:showVizHome=no&:toolbar=top&:tabs=yes&:language=en-US",
    );

    expect(() =>
      buildEmbed(
        "tableau",
        "https://online.tableau.com/t/corp/views/PrivateWorkbook/Sheet1",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "tableau",
        "https://public.tableau.com/authoring/DemoWorkbook/MainSheet",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "tableau",
        "https://public.tableau.com/views/DemoWorkbook/MainSheet?:ticket=secret",
        30,
      ),
    ).toThrow(Error);
  });

  it("builds Power BI public view embeds and rejects private workspace or reportEmbed links", () => {
    expect(
      buildEmbed(
        "powerbi",
        "https://app.powerbi.com/view?r=DemoPublicPowerBiReportView00001&pageName=ReportSection1&chromeless=1",
        30,
      ),
    ).toBe(
      "https://app.powerbi.com/view?r=DemoPublicPowerBiReportView00001&pageName=ReportSection1&chromeless=1",
    );

    expect(() =>
      buildEmbed(
        "powerbi",
        "https://app.powerbi.com/groups/me/reports/00000000-0000-4000-8000-000000000001",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "powerbi",
        "https://app.powerbi.com/reportEmbed?reportId=00000000-0000-4000-8000-000000000001",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "powerbi",
        "https://app.powerbi.com/view?r=DemoPublicPowerBiReportView00001&embedToken=abc",
        30,
      ),
    ).toThrow(Error);
  });

  it("builds public notion.site page embeds and rejects notion.so or spoofed subdomains", () => {
    expect(
      buildEmbed(
        "notion",
        "https://acme.notion.site/0123456789abcdef0123456789abcdef?v=abcdef0123456789abcdef0123456789&pvs=4",
        30,
      ),
    ).toBe(
      "https://acme.notion.site/0123456789abcdef0123456789abcdef?v=abcdef0123456789abcdef0123456789",
    );

    expect(() =>
      buildEmbed(
        "notion",
        "https://www.notion.so/acme/Page-0123456789abcdef0123456789abcdef",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "notion",
        "https://a.b.notion.site/Page-0123456789abcdef0123456789abcdef",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "notion",
        "https://login.notion.site/Page-0123456789abcdef0123456789abcdef",
        30,
      ),
    ).toThrow(Error);
  });

  it("builds PosterMyWall and Adobe Express public web view embeds and rejects editors", () => {
    expect(
      buildEmbed(
        "postermywall",
        "https://postermywall.com/index.php/poster/embed/0123456789abcdef0123456789abcdef",
        30,
      ),
    ).toBe(
      "https://www.postermywall.com/index.php/poster/view/0123456789abcdef0123456789abcdef",
    );
    expect(() =>
      buildEmbed(
        "postermywall",
        "https://www.postermywall.com/index.php/posterbuilder/load/0123456789abcdef",
        30,
      ),
    ).toThrow(Error);

    expect(
      buildEmbed(
        "adobe",
        "https://new.express.adobe.com/publishedV2/urn:aaid:sc:US:00000000-0000-4000-8000-000000000001",
        30,
      ),
    ).toBe(
      "https://new.express.adobe.com/publishedV2/urn:aaid:sc:US:00000000-0000-4000-8000-000000000001",
    );
    expect(
      buildEmbed("adobe", "https://express.adobe.com/video/DemoSignageVid01", 30),
    ).toBe("https://express.adobe.com/video/DemoSignageVid01/");
    expect(() =>
      buildEmbed(
        "adobe",
        "https://express.adobe.com/sp/design/post/urn:aaid:sc:US:00000000-0000-4000-8000-000000000001",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "adobe",
        "https://creativecloud.adobe.com/file/00000000-0000-4000-8000-000000000001",
        30,
      ),
    ).toThrow(Error);
  });

  it("builds Google Maps official embed URLs for traffic and rejects API key or redirect URLs", () => {
    expect(
      buildEmbed(
        "traffic",
        "https://www.google.com/maps/embed?pb=!1m14!1m12!1m3!1d12000!2d9.1900!3d45.4642!5m1!1e1&hl=it",
        30,
      ),
    ).toBe(
      "https://www.google.com/maps/embed?pb=!1m14!1m12!1m3!1d12000!2d9.1900!3d45.4642!5m1!1e1&hl=it",
    );

    expect(() =>
      buildEmbed(
        "traffic",
        "https://www.google.com/maps/embed/v1/view?key=not-allowed&center=45.46,9.19",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("traffic", "https://maps.app.goo.gl/DemoShortLink", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "traffic",
        "https://www.google.com/maps/embed?pb=!1sjavascript:alert(1)!2sbad",
        30,
      ),
    ).toThrow(Error);
  });

  it("builds TikTok official player URLs and rejects profiles or shorteners", () => {
    expect(
      buildEmbed(
        "tiktok",
        "https://m.tiktok.com/@whysignage/video/7123456789012345678",
        30,
      ),
    ).toBe(
      "https://www.tiktok.com/player/v1/7123456789012345678?autoplay=1&loop=1&rel=0",
    );

    expect(
      buildEmbed(
        "tiktok",
        "https://www.tiktok.com/player/v1/7123456789012345678?controls=0&loop=1",
        30,
      ),
    ).toBe(
      "https://www.tiktok.com/player/v1/7123456789012345678?autoplay=1&loop=1&rel=0",
    );

    expect(() =>
      buildEmbed("tiktok", "https://www.tiktok.com/@whysignage", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("tiktok", "https://vm.tiktok.com/ZM8DemoShort/", 30),
    ).toThrow(Error);
  });

  it("builds Instagram individual post and reel embeds and rejects profiles or stories", () => {
    expect(
      buildEmbed("instagram", "https://instagram.com/reels/DemoReel001/", 30),
    ).toBe("https://www.instagram.com/reel/DemoReel001/embed/");

    expect(
      buildEmbed(
        "instagram",
        "https://www.instagram.com/p/DemoPost001/embed/captioned/",
        30,
      ),
    ).toBe("https://www.instagram.com/p/DemoPost001/embed/");

    expect(() =>
      buildEmbed("instagram", "https://www.instagram.com/whysignage/", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "instagram",
        "https://www.instagram.com/stories/whysignage/123456789/",
        30,
      ),
    ).toThrow(Error);
  });

  it("builds Facebook public Page Plugin widgets and rejects private paths or smuggled hrefs", () => {
    expect(
      buildEmbed(
        "facebook",
        "https://m.facebook.com/pages/WhySignage/123456789012",
        30,
      ),
    ).toBe(
      "https://www.facebook.com/plugins/page.php?href=https%3A%2F%2Fwww.facebook.com%2Fpages%2FWhySignage%2F123456789012&tabs=timeline&adapt_container_width=true&hide_cover=false&show_facepile=false",
    );

    expect(
      buildEmbed(
        "facebook",
        "https://www.facebook.com/plugins/page.php?href=https%3A%2F%2Fwww.facebook.com%2FWhySignageOfficial&tabs=timeline,events&hide_cover=true&width=400&height=600",
        30,
      ),
    ).toBe(
      "https://www.facebook.com/plugins/page.php?href=https%3A%2F%2Fwww.facebook.com%2FWhySignageOfficial&tabs=timeline%2Cevents&adapt_container_width=true&hide_cover=true&show_facepile=false&width=400&height=600",
    );

    expect(() =>
      buildEmbed("facebook", "https://www.facebook.com/groups/private-group", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed("facebook", "https://www.facebook.com/login.php", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "facebook",
        "https://www.facebook.com/plugins/page.php?href=https%3A%2F%2Fevil.example%2Fphish",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "facebook",
        "https://www.facebook.com/plugins/page.php?href=https%3A%2F%2Fwww.facebook.com%2Fplugins%2Fpage.php",
        30,
      ),
    ).toThrow(Error);
  });

  it("builds Monday public share.monday.com board embeds and rejects private tenant boards", () => {
    expect(
      buildEmbed(
        "monday",
        "https://share.monday.com/embed/0123456789abcdef0123456789abcdef?r=euc1",
        30,
      ),
    ).toBe(
      "https://share.monday.com/boards/0123456789abcdef0123456789abcdef?r=euc1",
    );

    expect(() =>
      buildEmbed("monday", "https://acme.monday.com/boards/123456789012", 30),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "monday",
        "https://share.monday.com/boards/0123456789abcdef0123456789abcdef/edit",
        30,
      ),
    ).toThrow(Error);
    expect(() =>
      buildEmbed(
        "monday",
        "https://share.monday.com/boards/0123456789abcdef0123456789abcdef?r=invalid",
        30,
      ),
    ).toThrow(Error);
  });
});
