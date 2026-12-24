import { useTranslation } from 'react-i18next';
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { formatDate } from '@/lib/format';
import { currentLanguage } from '@/lib/i18n';

interface Point {
  date: string;
  value: number;
}

function compact(value: number) {
  return new Intl.NumberFormat(currentLanguage() === 'en' ? 'en-GB' : 'id-ID', { notation: value >= 10_000 ? 'compact' : 'standard', maximumFractionDigits: 1 }).format(value);
}

/** Joins days into weeks or months when a period is too long for one bar per day. */
function group(points: Point[]): { points: Point[]; unit: 'day' | 'week' | 'month' } {
  const unit = points.length <= 45 ? 'day' : points.length <= 190 ? 'week' : 'month';
  if (unit === 'day') return { points, unit };
  const sums = new Map<string, number>();
  points.forEach((p, i) => {
    const key = unit === 'month' ? `${p.date.slice(0, 7)}-01` : points[Math.floor(i / 7) * 7].date;
    sums.set(key, (sums.get(key) ?? 0) + p.value);
  });
  return { points: [...sums].map(([date, value]) => ({ date, value })), unit };
}

/** One measure over time as columns, with the same numbers as a table below. */
export function DayChart({ title, points, format }: { title: string; points: Point[]; format: (value: number) => string }) {
  const { t } = useTranslation();
  const data = group(points);
  const label = (date: string) => (data.unit === 'month' ? formatDate(date, 'monthYear') : data.unit === 'week' ? t('chart.weekFrom', { date: formatDate(date) }) : formatDate(date, 'full'));
  return (
    <figure className="min-w-0">
      <figcaption className="mb-3 font-bold">{title}</figcaption>
      <div className="h-56 text-ink-soft" aria-hidden>
        <ResponsiveContainer width="100%" height="100%">
          <BarChart data={data.points} margin={{ top: 8, right: 4, bottom: 0, left: 0 }} accessibilityLayer={false}>
            <CartesianGrid vertical={false} stroke="var(--line)" />
            <XAxis
              dataKey="date"
              tickFormatter={(d: string) => (data.unit === 'month' ? formatDate(d, 'month') : `${Number(d.slice(8))}/${Number(d.slice(5, 7))}`)}
              tick={{ fill: 'currentColor', fontSize: 12 }}
              axisLine={{ stroke: 'var(--line-strong)' }}
              tickLine={false}
              minTickGap={16}
            />
            <YAxis tickFormatter={compact} tick={{ fill: 'currentColor', fontSize: 12 }} axisLine={false} tickLine={false} width={48} allowDecimals={false} />
            <Tooltip
              cursor={{ fill: 'var(--sunken)' }}
              isAnimationActive={false}
              content={({ active, payload }) => {
                const point = (active && payload[0]?.payload) as Point | undefined;
                return point ? (
                  <div className="rounded-lg border bg-surface px-3 py-2 text-ink shadow-xl">
                    <p className="font-bold tabular-nums">{format(point.value)}</p>
                    <p className="text-sm text-ink-soft">{label(point.date)}</p>
                  </div>
                ) : null;
              }}
            />
            <Bar dataKey="value" fill="var(--chart)" radius={[4, 4, 0, 0]} maxBarSize={24} isAnimationActive={false} activeBar={{ fillOpacity: 0.75 }} />
          </BarChart>
        </ResponsiveContainer>
      </div>
      <details className="mt-2 text-sm">
        <summary className="min-h-8 cursor-pointer font-semibold text-brand">{t('chart.asTable')}</summary>
        <div className="mt-2 max-h-72 overflow-y-auto">
          <table className="w-full">
            <caption className="sr-only">{title}</caption>
            <tbody>
              {data.points.map((p) => (
                <tr key={p.date} className="border-b">
                  <th scope="row" className="py-1 text-left font-normal">
                    {label(p.date)}
                  </th>
                  <td className="py-1 text-right tabular-nums">{format(p.value)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </figure>
  );
}
