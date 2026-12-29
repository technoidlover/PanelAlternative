import { useId, useState, type FormEvent } from 'react';
import { api, ApiError } from '../api/client';
import type { BrowserSession, HealthResponse, Role } from '../api/types';
import { panelPasswordHint, validPanelPassword } from '../utils/panelPassword';
import '../styles/login.css';

interface LoginViewProps {
  health: HealthResponse | null;
  healthError: string | null;
  healthLoading: boolean;
  exchangingBootToken: boolean;
  bootExchangeError: string | null;
  onRetryHealth: () => void;
  onAuthenticated: (session: BrowserSession) => void;
}

const LOGIN_LOCALE_KEY = 'hosting-native.login-locale';
const loginEnglish: Record<string, string> = {
  'Đăng nhập': 'Log in', 'Đăng nhập quản trị': 'Server Administration', 'Đăng nhập người dùng': 'Hosting Control Panel',
  'Tên đăng nhập quản trị': 'Username', 'Tên đăng nhập hosting': 'Username', 'Mật khẩu quản trị': 'Password', 'Mật khẩu hosting': 'Password',
  'Nhập tên đăng nhập': 'Enter your username', 'Nhập mật khẩu': 'Enter your password', 'Đang đăng nhập...': 'Logging in…',
  'Đang kết nối...': 'Connecting…', 'Chưa kết nối được với dịch vụ': 'Unable to connect to the service', 'Vui lòng thử lại sau.': 'Please try again later.', 'Thử lại': 'Try again',
  'Đăng nhập thất bại': 'Login failed', 'Tên đăng nhập hoặc mật khẩu không hợp lệ, hoặc đăng nhập tạm bị khóa.': 'The username or password is incorrect, or login is temporarily locked.',
  'Chưa đăng nhập được. Vui lòng thử lại sau.': 'Unable to log in. Please try again later.',
  'Đang xác thực liên kết đăng nhập': 'Verifying your login link…', 'Liên kết đăng nhập không hợp lệ hoặc đã hết hạn': 'This login link is invalid or has expired',
  'Đăng nhập bằng mật khẩu hoặc yêu cầu liên kết mới.': 'Log in with your password or request a new link.',
  'Đăng nhập bằng API key': 'Log in with an API key', 'Khóa API quản trị': 'Administrator API key', 'Nhập khóa API quản trị': 'Enter your administrator API key',
  'Dùng khóa API do quản trị viên cung cấp.': 'Use the API key provided by your administrator.', 'Vui lòng nhập khóa API quản trị.': 'Enter an administrator API key.',
  'Không đăng nhập được bằng khóa API. Kiểm tra khóa và thử lại.': 'Unable to log in. Check the API key and try again.', 'Không thể kết nối tới máy chủ để đăng nhập.': 'Unable to connect to the login server.',
  'Đăng nhập bằng mã một lần': 'Use a one-time login code', 'Mã đăng nhập một lần': 'One-time login code', 'Nhập mã đăng nhập': 'Enter your login code',
  'Đăng nhập bằng mã': 'Log in with code', 'Đang xác thực...': 'Verifying…', 'Vui lòng nhập mã đăng nhập một lần.': 'Enter a one-time login code.',
  'Mã đăng nhập không hợp lệ hoặc đã hết hạn. Hãy yêu cầu mã mới.': 'The login code is invalid or expired. Request a new code.', 'Không thể đổi mã đăng nhập một lần.': 'Unable to verify the login code.',
};

function readLoginLocale(): 'vi' | 'en' {
  try { return typeof window !== 'undefined' && window.localStorage.getItem(LOGIN_LOCALE_KEY) === 'en' ? 'en' : 'vi'; } catch { return 'vi'; }
}

export function LoginView({
  health,
  healthError,
  healthLoading,
  exchangingBootToken,
  bootExchangeError,
  onRetryHealth,
  onAuthenticated,
}: LoginViewProps) {
  const [locale, setLocale] = useState<'vi' | 'en'>(readLoginLocale);
  const t = (value: string) => locale === 'en' ? loginEnglish[value] ?? value : value;
  const chooseLocale = (value: 'vi' | 'en') => { setLocale(value); try { window.localStorage.setItem(LOGIN_LOCALE_KEY, value); } catch { /* Language selection still works for this page. */ } };
  const [apiKey, setApiKey] = useState('');
  const [oneTimeToken, setOneTimeToken] = useState('');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [submitting, setSubmitting] = useState<'key' | 'token' | 'password' | null>(null);
  const [formError, setFormError] = useState<{
    message: string;
    code?: string;
    requestId?: string;
  } | null>(null);

  const keyInputId = useId();
  const keyHintId = useId();
  const tokenInputId = useId();
  const tokenHintId = useId();
  const usernameId = useId();
  const passwordId = useId();
  const formErrorId = useId();

  const role: Role = health?.role ?? 'admin';

  const handlePasswordLogin = async (e: FormEvent) => {
    e.preventDefault();
    const submittedPassword = password;
    setPassword('');
    if (submitting || exchangingBootToken || !health || healthLoading || healthError) return;
    if (!username || !validPanelPassword(submittedPassword)) {
      setFormError({ message: locale === 'en' ? 'Enter your username and a valid password (16–128 printable ASCII characters, without spaces).' : `Nhập tên đăng nhập và mật khẩu hợp lệ. ${panelPasswordHint}` });
      return;
    }
    setSubmitting('password'); setFormError(null);
    try {
      onAuthenticated(await (health.role === 'admin'
        ? api.loginAdminPassword(username, submittedPassword)
        : api.loginPassword(username, submittedPassword)));
    } catch (err) {
      setFormError({ message: err instanceof ApiError && err.status === 401
        ? 'Tên đăng nhập hoặc mật khẩu không hợp lệ, hoặc đăng nhập tạm bị khóa.'
        : 'Chưa đăng nhập được. Vui lòng thử lại sau.' });
    } finally { setSubmitting(null); }
  };

  const handleAdminLogin = async (e: FormEvent) => {
    e.preventDefault();
    if (submitting || exchangingBootToken || !health || healthLoading || healthError) return;
    const submittedKey = apiKey.trim();
    // Clear key from React state immediately on submit; never persist it.
    setApiKey('');
    if (!submittedKey) {
      setFormError({ message: 'Vui lòng nhập khóa API quản trị.' });
      return;
    }

    setSubmitting('key');
    setFormError(null);
    try {
      const session = await api.loginAdmin(submittedKey);
      onAuthenticated(session);
    } catch (err) {
      if (err instanceof ApiError) {
        setFormError({
          message: 'Không đăng nhập được bằng khóa API. Kiểm tra khóa và thử lại.',
          code: err.code,
          requestId: err.requestId,
        });
      } else {
        setFormError({ message: 'Không thể kết nối tới máy chủ để đăng nhập.' });
      }
    } finally {
      setSubmitting(null);
    }
  };

  const handleTokenExchange = async (e: FormEvent) => {
    e.preventDefault();
    if (submitting || exchangingBootToken || !health || healthLoading || healthError) return;
    const submittedToken = oneTimeToken.trim();
    setOneTimeToken('');
    if (!submittedToken) {
      setFormError({ message: 'Vui lòng nhập mã đăng nhập một lần.' });
      return;
    }

    setSubmitting('token');
    setFormError(null);
    try {
      const session = await api.exchangeToken(submittedToken);
      onAuthenticated(session);
    } catch (err) {
      if (err instanceof ApiError) {
        setFormError({
          message: 'Mã đăng nhập không hợp lệ hoặc đã hết hạn. Hãy yêu cầu mã mới.',
          code: err.code,
          requestId: err.requestId,
        });
      } else {
        setFormError({ message: 'Không thể đổi mã đăng nhập một lần.' });
      }
    } finally {
      setSubmitting(null);
    }
  };

  return (
    <div className="login-page auth-wrap" data-service={health?.role ?? 'pending'} lang={locale}>
      <main id="main-content" className="auth-sheet" tabIndex={-1} aria-labelledby="login-title">
        <header className="login-heading auth-brand">
          <div className="login-brand">Hosting Native</div>
          <h1 id="login-title">{t(!health ? 'Đăng nhập' : role === 'admin' ? 'Đăng nhập quản trị' : 'Đăng nhập người dùng')}</h1>
        </header>

        {healthLoading ? (
          <div className="banner info" role="status">
            <div className="banner-body">
              <div className="banner-title">{t('Đang kết nối...')}</div>
            </div>
          </div>
        ) : null}

        {healthError ? (
          <div className="banner error" role="alert">
            <div className="banner-body">
              <div className="banner-title">{t('Chưa kết nối được với dịch vụ')}</div>
              <div className="banner-meta">{t('Vui lòng thử lại sau.')}</div>
            </div>
            <button type="button" className="btn btn-sm" onClick={onRetryHealth}>
              {t('Thử lại')}
            </button>
          </div>
        ) : null}

        {exchangingBootToken ? (
          <div className="banner info" role="status">
            <div className="banner-body">
              <div className="banner-title">{t('Đang xác thực liên kết đăng nhập')}</div>
            </div>
          </div>
        ) : null}

        {bootExchangeError ? (
          <div className="banner error" role="alert">
            <div className="banner-body">
              <div className="banner-title">{t('Liên kết đăng nhập không hợp lệ hoặc đã hết hạn')}</div>
              <div className="banner-meta">{t('Đăng nhập bằng mật khẩu hoặc yêu cầu liên kết mới.')}</div>
            </div>
          </div>
        ) : null}

        {formError ? (
          <div id={formErrorId} className="banner error" role="alert">
            <div className="banner-body">
              <div className="banner-title">{t('Đăng nhập thất bại')}</div>
              <div className="banner-meta">
                {t(formError.message)}
              </div>
            </div>
          </div>
        ) : null}

        {health && !healthLoading && !healthError ? <form onSubmit={handlePasswordLogin} className="field login-password-form" aria-busy={submitting === 'password'} aria-describedby={formError ? formErrorId : undefined} noValidate>
          <label htmlFor={usernameId}>{t(role === 'admin' ? 'Tên đăng nhập quản trị' : 'Tên đăng nhập hosting')}</label>
          <input id={usernameId} name="username" className="input" autoComplete="username" autoCapitalize="none" placeholder={t('Nhập tên đăng nhập')} spellCheck={false} value={username}
            onChange={e => setUsername(e.target.value)} disabled={submitting !== null || exchangingBootToken} />
          <label htmlFor={passwordId}>{t(role === 'admin' ? 'Mật khẩu quản trị' : 'Mật khẩu hosting')}</label>
          <input id={passwordId} name="password" className="input" type="password" autoComplete="current-password" placeholder={t('Nhập mật khẩu')} spellCheck={false} value={password}
            onChange={e => setPassword(e.target.value)} disabled={submitting !== null || exchangingBootToken} />
          <div className="form-actions"><button className="btn btn-primary" type="submit" disabled={submitting !== null || exchangingBootToken}>
            {t(submitting === 'password' ? 'Đang đăng nhập...' : 'Đăng nhập')}
          </button></div>
        </form> : null}

        {health && !healthLoading && !healthError && role === 'admin' ? (
          <details className="auth-alternative">
          <summary>{t('Đăng nhập bằng API key')}</summary>
          <form onSubmit={handleAdminLogin} className="field" aria-busy={submitting === 'key'} aria-describedby={formError ? formErrorId : undefined} noValidate>
            <label htmlFor={keyInputId}>{t('Khóa API quản trị')}</label>
            <input
              id={keyInputId}
              className="input mono"
              type="password"
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              autoComplete="off"
              spellCheck={false}
              aria-describedby={keyHintId}
              placeholder={t('Nhập khóa API quản trị')}
              disabled={submitting !== null || exchangingBootToken}
            />
            <p id={keyHintId} className="field-hint">
              {t('Dùng khóa API do quản trị viên cung cấp.')}
            </p>
            <div className="form-actions">
              <button
                type="submit"
                className="btn btn-primary"
                disabled={submitting !== null || exchangingBootToken}
              >
                {t(submitting === 'key' ? 'Đang đăng nhập...' : 'Đăng nhập bằng API key')}
              </button>
            </div>
          </form>
          </details>
        ) : null}

        {health && !healthLoading && !healthError ? <details className="auth-alternative">
          <summary>{t('Đăng nhập bằng mã một lần')}</summary>
        <form
          onSubmit={handleTokenExchange}
          className="field"
          aria-busy={submitting === 'token'}
          aria-describedby={formError ? formErrorId : undefined}
          noValidate
        >
          <label htmlFor={tokenInputId}>
            {t('Mã đăng nhập một lần')}
          </label>
          <input
            id={tokenInputId}
            className="input mono"
            type="password"
            value={oneTimeToken}
            onChange={(e) => setOneTimeToken(e.target.value)}
            autoComplete="off"
            spellCheck={false}
            aria-describedby={tokenHintId}
            placeholder={t('Nhập mã đăng nhập')}
            disabled={submitting !== null || exchangingBootToken}
          />
          <p id={tokenHintId} className="field-hint">
            {locale === 'en' ? 'Use the code issued for this account and service.' : `Dùng mã được cấp cho tài khoản ${role === 'admin' ? 'quản trị' : 'hosting'} của bạn.`}
          </p>
          <div className="form-actions">
            <button
              type="submit"
              className="btn"
              disabled={submitting !== null || exchangingBootToken}
            >
              {t(submitting === 'token' ? 'Đang xác thực...' : 'Đăng nhập bằng mã')}
            </button>
          </div>
        </form>
        </details> : null}
        <footer className="login-footer">
          <nav aria-label={locale === 'en' ? 'Login language' : 'Ngôn ngữ đăng nhập'} className="login-languages">
            <button type="button" lang="vi" aria-pressed={locale === 'vi'} onClick={() => chooseLocale('vi')}>Tiếng Việt</button>
            <button type="button" lang="en" aria-pressed={locale === 'en'} onClick={() => chooseLocale('en')}>English</button>
          </nav>
          <p>{locale === 'en' ? 'Login language' : 'Ngôn ngữ trang đăng nhập'}</p>
        </footer>
      </main>
    </div>
  );
}
