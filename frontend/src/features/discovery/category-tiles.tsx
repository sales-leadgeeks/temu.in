import { Camera, Car, Dumbbell, GraduationCap, HeartPulse, type LucideIcon, MessagesSquare, PawPrint, Scissors, Shapes } from 'lucide-react';
import type { CSSProperties } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { cn } from '@/lib/cn';
import { categoryName, useCategories } from './category';

const icons: Record<string, LucideIcon> = {
  kecantikan: Scissors,
  kesehatan: HeartPulse,
  kebugaran: Dumbbell,
  konsultasi: MessagesSquare,
  studio: Camera,
  pendidikan: GraduationCap,
  otomotif: Car,
  hewan: PawPrint
};
// Neighbours differ, and a category has the same colours wherever it stands.
const colours = [
  ['--c1', '--c2'],
  ['--c2', '--c3'],
  ['--c1', '--c3']
];

/** A small jelly block for a kind of business. */
export function CategoryIcon({ slug, className }: { slug: string; className?: string }) {
  const Icon = icons[slug] ?? Shapes;
  const place = Object.keys(icons).indexOf(slug);
  const [a, b] = colours[(place < 0 ? Object.keys(icons).length : place) % colours.length];
  return (
    <span aria-hidden className={cn('ls-icon shrink-0', className)} style={{ '--a': `var(${a})`, '--b': `var(${b})` } as CSSProperties}>
      <Icon className="size-[46%]" strokeWidth={2.25} />
    </span>
  );
}

/**
 * Every kind of business. On a phone a row to push aside, so that the free hour
 * stays on the first screen. Whatever the width of the phone, the last tile in
 * sight is cut in half: that is what says there are more.
 */
export function CategoryTiles() {
  const { t } = useTranslation();
  const categories = useCategories();
  return (
    <nav aria-label={t('home.categories')} className="min-h-43 max-sm:-mx-4">
      {categories.length > 0 && (
        <>
          <p className="text-soft max-sm:px-4">{t('home.orPick')}</p>
          {/* The room above and below is for the shadows, which a row that scrolls would cut off. */}
          <ul className="flex pt-4 pb-6 [--shown:3.5] max-sm:overflow-x-auto max-sm:px-3 min-[390px]:[--shown:4.5] min-[480px]:[--shown:5.5] sm:grid sm:gap-x-1 sm:grid-cols-5 sm:gap-y-5 lg:grid-cols-9">
            {categories.map((c) => (
              <li key={c.slug} className="max-sm:w-[calc((100vw-0.75rem)/var(--shown))] max-sm:shrink-0">
                <Link to={`/search?category=${c.slug}`} viewTransition className="ls-lift grid justify-items-center gap-2.5 rounded-[18px] py-1 text-center text-sm max-sm:text-balance sm:px-1 sm:text-[0.9375rem] leading-tight font-medium hover:text-pen">
                  <CategoryIcon slug={c.slug} className="size-15 rounded-[20px]" />
                  {categoryName(c)}
                </Link>
              </li>
            ))}
          </ul>
        </>
      )}
    </nav>
  );
}
