import { useState } from 'react';
import type { FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { ApiError, apiClient } from '../api/client';
import { useAuth } from '../context/AuthContext';
import { formatDateTime } from '../utils/format';

export function AccountPage() {
  const { user, setUser, logout } = useAuth();
  const navigate = useNavigate();

  const [fullName, setFullName] = useState(user?.full_name || '');
  const [profileMsg, setProfileMsg] = useState('');
  const [profileErr, setProfileErr] = useState('');
  const [savingProfile, setSavingProfile] = useState(false);

  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [pwMsg, setPwMsg] = useState('');
  const [pwErr, setPwErr] = useState('');
  const [savingPw, setSavingPw] = useState(false);

  const handleSaveProfile = async (e: FormEvent) => {
    e.preventDefault();
    setProfileErr('');
    setProfileMsg('');
    if (fullName.trim().length < 2) {
      setProfileErr('Имя должно содержать минимум 2 символа');
      return;
    }
    setSavingProfile(true);
    try {
      const res = await apiClient.updateAccount(fullName.trim());
      setUser(res.user);
      setProfileMsg('Профиль обновлён');
    } catch (err) {
      setProfileErr(err instanceof ApiError ? err.message : 'Ошибка обновления профиля');
    } finally {
      setSavingProfile(false);
    }
  };

  const handleChangePassword = async (e: FormEvent) => {
    e.preventDefault();
    setPwErr('');
    setPwMsg('');
    if (newPassword.length < 8 || !/[A-Za-z]/.test(newPassword) || !/[0-9]/.test(newPassword)) {
      setPwErr('Новый пароль должен быть от 8 символов и содержать букву и цифру');
      return;
    }
    setSavingPw(true);
    try {
      await apiClient.changePassword(currentPassword, newPassword);
      setCurrentPassword('');
      setNewPassword('');
      setPwMsg('Пароль изменён. Все прежние сессии отозваны — выполните повторный вход.');
      await logout();
      navigate('/login', { replace: true });
    } catch (err) {
      setPwErr(err instanceof ApiError ? err.message : 'Не удалось изменить пароль');
    } finally {
      setSavingPw(false);
    }
  };

  return (
    <div>
      <div className="page-header">
        <div>
          <h1 className="page-title">Аккаунт и безопасность</h1>
          <p className="page-subtitle">Управление данными профиля и паролем</p>
        </div>
      </div>

      <div className="grid-2">
        <section className="card">
          <h2 style={{ margin: '0 0 0.85rem', fontSize: '1.05rem' }}>Профиль</h2>
          {profileErr && <div className="alert-banner alert-error">{profileErr}</div>}
          {profileMsg && <div className="alert-banner alert-success">{profileMsg}</div>}

          <form className="form-grid" onSubmit={handleSaveProfile}>
            <div className="field">
              <label>Email</label>
              <input className="input" value={user?.email || ''} disabled />
            </div>
            <div className="field">
              <label htmlFor="acc-name">Имя</label>
              <input
                id="acc-name"
                className="input"
                value={fullName}
                onChange={(e) => setFullName(e.target.value)}
                minLength={2}
                maxLength={100}
                required
              />
            </div>
            {user && (
              <p className="muted" style={{ margin: 0 }}>
                Аккаунт создан: {formatDateTime(user.created_at)}
              </p>
            )}
            <button type="submit" className="btn btn-primary" disabled={savingProfile}>
              {savingProfile ? 'Сохранение...' : 'Сохранить имя'}
            </button>
          </form>
        </section>

        <section className="card">
          <h2 style={{ margin: '0 0 0.85rem', fontSize: '1.05rem' }}>Смена пароля</h2>
          {pwErr && <div className="alert-banner alert-error">{pwErr}</div>}
          {pwMsg && <div className="alert-banner alert-success">{pwMsg}</div>}

          <form className="form-grid" onSubmit={handleChangePassword}>
            <div className="field">
              <label htmlFor="acc-cur-pw">Текущий пароль</label>
              <input
                id="acc-cur-pw"
                className="input"
                type="password"
                required
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
              />
            </div>
            <div className="field">
              <label htmlFor="acc-new-pw">Новый пароль</label>
              <input
                id="acc-new-pw"
                className="input"
                type="password"
                required
                minLength={8}
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                placeholder="Минимум 8 символов, буква и цифра"
              />
            </div>
            <button type="submit" className="btn btn-secondary" disabled={savingPw}>
              {savingPw ? 'Обновление...' : 'Обновить пароль'}
            </button>
          </form>
        </section>
      </div>
    </div>
  );
}
