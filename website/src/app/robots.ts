import type { MetadataRoute } from "next";
import { SITE_URL } from "@/lib/site";

/** Generated at build time: /robots.txt. */
export default function robots(): MetadataRoute.Robots {
  return {
    rules: [
      {
        userAgent: "*",
        allow: "/",
        // Nothing here needs crawling; these only burn budget.
        disallow: ["/api/"],
      },
    ],
    sitemap: `${SITE_URL}/sitemap.xml`,
    host: SITE_URL,
  };
}
