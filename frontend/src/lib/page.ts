import { useEffect } from 'react';

const siteName = 'Temu.in';

function meta(attribute: 'name' | 'property', key: string, content: string) {
  let tag = document.head.querySelector<HTMLMetaElement>(`meta[${attribute}="${key}"]`);
  if (!tag) {
    tag = document.createElement('meta');
    tag.setAttribute(attribute, key);
    document.head.append(tag);
  }
  tag.content = content;
}

export interface PageMeta {
  title: string;
  description?: string;
  image?: string;
  /** Private and temporary pages stay out of search engines. */
  index?: boolean;
  /** schema.org data for search engines. */
  structuredData?: object;
}

/** Sets the title and the tags search engines and link previews read. */
export function usePageMeta({ title, description, image, index = false, structuredData }: PageMeta) {
  const data = structuredData && JSON.stringify(structuredData);
  useEffect(() => {
    document.title = title === siteName ? title : `${title} · ${siteName}`;
    meta('property', 'og:title', title);
    meta('property', 'og:site_name', siteName);
    meta('property', 'og:type', 'website');
    meta('property', 'og:url', window.location.href);
    meta('name', 'robots', index ? 'index,follow' : 'noindex');
    if (description) {
      meta('name', 'description', description);
      meta('property', 'og:description', description);
    }
    meta('property', 'og:image', new URL(image ?? '/og.png', window.location.origin).href);
    let canonical = document.head.querySelector<HTMLLinkElement>('link[rel="canonical"]');
    if (!canonical) {
      canonical = document.createElement('link');
      canonical.rel = 'canonical';
      document.head.append(canonical);
    }
    canonical.href = window.location.origin + window.location.pathname;
  }, [title, description, image, index]);

  useEffect(() => {
    if (!data) return;
    const script = document.createElement('script');
    script.type = 'application/ld+json';
    script.textContent = data;
    document.head.append(script);
    return () => script.remove();
  }, [data]);
}
