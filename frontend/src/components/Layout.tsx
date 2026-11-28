import { Bell, LogOut, Plane, User as UserIcon } from 'lucide-react';
import { NavLink, Outlet, useNavigate } from 'react-router-dom';
import { useAuth } from '../context/AuthContext';

export function Layout() {
  const { user, logout } = useAuth();
  const navigate = useNavigate();

  const handleLogout = async () => {
    await logout();
    navigate('/login', { replace: true });
  };

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="topbar-inner">
          <NavLink to="/" className="brand">
            <span className="brand-icon">
              <Plane size={18} />
            </span>
            <span>SkyDrop MVP</span>
          </NavLink>

          <nav className="nav-links" aria-label="Основная навигация">
            <NavLink to="/" end className={({ isActive }) => `nav-link ${isActive ? 'active' : ''}`}>
              <Plane size={16} />
              <span>Билеты и прогнозы</span>
            </NavLink>
            <NavLink to="/alerts" className={({ isActive }) => `nav-link ${isActive ? 'active' : ''}`}>
              <Bell size={16} />
              <span>Алерты</span>
            </NavLink>
            <NavLink to="/account" className={({ isActive }) => `nav-link ${isActive ? 'active' : ''}`}>
              <UserIcon size={16} />
              <span>Аккаунт</span>
            </NavLink>
          </nav>

          <div className="user-actions">
            {user && <span className="user-chip">{user.full_name}</span>}
            <button type="button" className="btn btn-secondary btn-sm" onClick={handleLogout}>
              <LogOut size={15} />
              <span>Выйти</span>
            </button>
          </div>
        </div>
      </header>

      <main className="main-container">
        <Outlet />
      </main>
    </div>
  );
}
