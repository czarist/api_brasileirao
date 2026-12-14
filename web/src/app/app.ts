import { Component, OnInit, inject } from '@angular/core';
import { Router, RouterLink, RouterOutlet } from '@angular/router';
import { PortalApi } from './portal-api';

@Component({
  selector: 'app-root',
  imports: [RouterOutlet, RouterLink],
  template: `
    <header class="topbar">
      <a routerLink="/" class="brand">
        <span class="brand-mark" aria-hidden="true"></span>
        API Brasileirão
      </a>
      <nav>
        @if (api.me(); as me) {
          <a routerLink="/dashboard">Dashboard</a>
          <button type="button" class="link" (click)="signOut()">Sign out</button>
          <img class="avatar" [src]="me.avatar_url" alt="" width="28" height="28" />
        } @else {
          <a class="button small" href="/auth/github/login">Sign in with GitHub</a>
        }
      </nav>
    </header>
    <main>
      <router-outlet />
    </main>
    <footer class="footer">
      Data collected from the public sites of the CBF and the state federations.
    </footer>
  `,
})
export class App implements OnInit {
  protected readonly api = inject(PortalApi);
  private readonly router = inject(Router);

  ngOnInit(): void {
    this.api.loadMe().catch(() => undefined);
  }

  protected async signOut(): Promise<void> {
    try {
      await this.api.logout();
    } finally {
      await this.router.navigateByUrl('/');
    }
  }
}
