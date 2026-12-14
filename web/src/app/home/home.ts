import { DecimalPipe } from '@angular/common';
import { Component, OnInit, inject, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { PortalApi, PortalConfig } from '../portal-api';

@Component({
  selector: 'app-home',
  imports: [DecimalPipe, RouterLink],
  template: `
    @if (login() === 'failed') {
      <p class="notice error" role="alert">GitHub sign-in did not finish. Try again.</p>
    }

    <section class="hero">
      <h1>Brazilian football data, one HTTP call away.</h1>
      <p class="lead">
        Standings, rounds, and matches for Série A–D, the Copa do Brasil, and the state championships.
        Sign in with GitHub, create a key, and send it with your requests.
      </p>
      <div class="actions">
        @if (api.me()) {
          <a class="button" routerLink="/dashboard">Open your dashboard</a>
        } @else {
          <a class="button" href="/auth/github/login">Sign in with GitHub</a>
        }
        @if (config(); as c) {
          <a class="button secondary" [href]="c.api_url + '/docs'">Read the API docs</a>
        }
      </div>
    </section>

    <section class="steps">
      <article>
        <span class="step">1</span>
        <h2>Sign in</h2>
        <p>Use your GitHub account. We store your GitHub id and username, nothing else.</p>
      </article>
      <article>
        <span class="step">2</span>
        <h2>Create a key</h2>
        <p>The key is shown once. Keep it on your server, not in front-end code.</p>
      </article>
      <article>
        <span class="step">3</span>
        <h2>Call the API</h2>
        <p>Send it in the <code>Authorization</code> header.</p>
      </article>
    </section>

    @if (config(); as c) {
      <section class="card">
        <h2>Example</h2>
        <pre><code>curl -H "Authorization: Bearer bra_your_key" \\
  {{ c.api_url }}/api/v1/competitions/brasileirao-serie-a/seasons/2026/standings</code></pre>
        <h2>Limits</h2>
        <ul class="limits">
          <li><strong>{{ c.key_daily_limit | number }}</strong> requests per day for each account with a key.</li>
          @if (c.anon_daily_limit > 0) {
            <li><strong>{{ c.anon_daily_limit | number }}</strong> requests per day without a key, per IP address.</li>
          } @else {
            <li>Requests without a key are refused.</li>
          }
          <li>Up to <strong>{{ c.max_keys }}</strong> active keys per account. The quota is shared by all of them.</li>
          <li>The day resets at 00:00 UTC. Each response carries <code>X-RateLimit-Remaining</code>.</li>
        </ul>
      </section>
    }
  `,
})
export class Home implements OnInit {
  protected readonly api = inject(PortalApi);
  /** The ?login= query parameter. The backend sets it to "failed". */
  readonly login = input<string>();
  protected readonly config = signal<PortalConfig | null>(null);

  async ngOnInit(): Promise<void> {
    try {
      this.config.set(await this.api.config());
    } catch {
      this.config.set(null);
    }
  }
}
