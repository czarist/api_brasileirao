import { inject } from '@angular/core';
import { CanActivateFn, Router, Routes } from '@angular/router';
import { Dashboard } from './dashboard/dashboard';
import { Home } from './home/home';
import { PortalApi } from './portal-api';

/** Sends visitors without a session back to the home page. */
export const signedIn: CanActivateFn = async () => {
  const api = inject(PortalApi);
  const router = inject(Router);
  try {
    return (await api.loadMe()) ? true : router.parseUrl('/');
  } catch {
    return router.parseUrl('/');
  }
};

export const routes: Routes = [
  { path: '', component: Home, title: 'API Brasileirão' },
  { path: 'dashboard', component: Dashboard, canActivate: [signedIn], title: 'Dashboard · API Brasileirão' },
  { path: '**', redirectTo: '' },
];
