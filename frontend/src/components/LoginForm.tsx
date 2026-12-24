import { useState } from 'react';
import { Link } from 'react-router';
import { getApiErrorMessage, login } from '../api';
import { useAppStore } from '../store/app-store';
import toast from '../lib/toast';

export default function LoginForm({ onLogin }: { onLogin?: () => void }) {
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const setUser = useAppStore((s) => s.setUser);

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setLoading(true);
    setError(null);
    try {
      const data = await login(email, password);
      setUser(data.user);
      toast.success('Login successful');
      onLogin?.();
    } catch (err: unknown) {
      const msg = getApiErrorMessage(err, 'Login failed');
      setError(msg);
      toast.error(msg);
    } finally {
      setLoading(false);
    }
  }

  return (
    <form onSubmit={handleSubmit} className="max-w-sm">
      <h2 className="text-xl font-semibold mb-4">Login</h2>
      <div className="mb-2">
        <label htmlFor="login-email" className="block text-sm">Email</label>
        <input id="login-email" type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} className="w-full rounded border p-2" />
      </div>
      <div className="mb-2">
        <label htmlFor="login-password" className="block text-sm">Password</label>
        <input id="login-password" type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} className="w-full rounded border p-2" />
      </div>
      <button className="rounded bg-primary px-3 py-1 text-white flex items-center gap-2" disabled={loading} type="submit">
        {loading ? (
          <>
            <svg className="animate-spin" viewBox="0 0 24 24" width="16" height="16"><circle cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4" opacity="0.2" /><path d="M22 12a10 10 0 00-10-10" stroke="currentColor" strokeWidth="4" strokeLinecap="round" /></svg>
            <span>Logging in...</span>
          </>
        ) : (
          'Login'
        )}
      </button>
      {error && <p className="mt-2 text-sm text-red-600">{error}</p>}
      <p className="mt-4 flex gap-4 text-sm">
        <Link to="/register" className="text-primary underline">Daftar</Link>
        <Link to="/forgot-password" className="text-primary underline">Lupa password</Link>
      </p>
    </form>
  );
}
