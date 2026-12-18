<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# Services and Portainer

**Settings → Services** lists every container on your server, both the ones that make up Cloud Companion and the ones you
run yourself, and lets you start, stop and restart them and read their recent log. It works through
[Portainer](https://www.portainer.io/), a container manager. You can use the Portainer that a Cloud Companion board
installs, or connect a Portainer you already run.

The Services page is available to the owner only.

## Before you begin

Portainer manages the whole Docker engine of the machine it runs on. It has full access to the Docker socket, so anyone who
can sign in to Portainer, or who has one of its access tokens, controls that machine. Use a strong password, and keep
access tokens private.

## Turn on Portainer

**On a Cloud Companion board**

1. Open **Settings → Features**.
2. Select **Portainer**, then enter a password of at least 12 characters for Portainer's `admin` account. You sign in to
   Portainer with this password, and Cloud Companion uses it to connect.

Portainer's own pages are at `https://<your board>:9443`. Portainer uses its own certificate, so your browser shows a
warning the first time.

To change the password, open **Settings → Features**, select **Portainer**, then **Settings**. Cloud Companion changes it
in Portainer too. Change it there rather than in Portainer itself: if it is changed in Portainer, the Services page cannot
connect until you change it back in Portainer.

**With Docker Compose**

1. Set `PHECLOUD_PORTAINER_PASSWORD` to a password for Portainer's `admin` account.
2. Run:

   ```
   docker compose -f docker-compose.yml -f docker-compose.portainer.yml up -d
   ```

## Connect a Portainer you already run

You can connect any Portainer CE server, on the same machine or on another one.

1. In Portainer, open **My account**, select **Access tokens**, and add a token. Copy the token.
2. In Cloud Companion, open **Settings → Services**.
3. Enter Portainer's address, such as `https://192.168.1.20:9443`, and the access token.
4. If Portainer uses its own self-signed certificate, select **Accept Portainer's own certificate (self-signed)**.
5. Select **Connect**. Cloud Companion checks the address and the token before it saves them.

The access token is stored encrypted, like the passwords of your accounts in **Connections**. To change the address or the
token, select **Change**. To remove the connection, select **Disconnect**; Portainer itself is not changed.

You can also set the connection with environment variables, in which case the page does not offer to change it.

### Settings

| Variable | Description |
|---|---|
| `PHECLOUD_PORTAINER_URL` | Portainer's address, such as `https://192.168.1.20:9443`. |
| `PHECLOUD_PORTAINER_TOKEN` | An access token from Portainer. |
| `PHECLOUD_PORTAINER_USER`, `PHECLOUD_PORTAINER_PASSWORD` | A Portainer user name and password, used when no token is set. Default user name: `admin`. |
| `PHECLOUD_PORTAINER_INSECURE` | `true` accepts a certificate that is not trusted, such as Portainer's own self-signed certificate. |
| `PHECLOUD_PORTAINER_PUBLIC_URL` | The address that **Open Portainer** opens, if it differs from `PHECLOUD_PORTAINER_URL`. |
| `PHE_PORTAINER_PORT` | The port of Portainer's own pages, with `docker-compose.portainer.yml`. Default: `9443`. |

## Manage services

1. Open **Settings → Services**. If Portainer manages more than one environment, choose one under **Environment**.
2. Containers are grouped under **Cloud Companion** and **Other services**. Each one shows its state, image, status and,
   if it belongs to one, its stack.
3. Select **Manage** next to a container to see its details and to:

   | Action | Result |
   |---|---|
   | **Show log** | Shows the last 200 lines the container wrote. |
   | **Start** | Starts a stopped container. |
   | **Restart** | Stops and starts a running container. |
   | **Stop** | Stops a running container, after you confirm. It stays stopped until you start it again. |

Containers whose names start with `phe-`, and the other containers of the same Compose project, are listed under **Cloud
Companion**. If you stop one of them, the features that use it stop working until you start it again. If you stop the
container that runs Cloud Companion itself (`phe-cloud`), the web app disconnects; start it again in Portainer.

To create, change or remove containers and stacks, select **Open Portainer**.

## Where your data is stored

| Data | Location |
|---|---|
| Portainer's settings and users | `phecloud-portainer` volume |
| The address and access token of a Portainer you connected | Cloud Companion's database; the token is encrypted |

On a Cloud Companion board, the `phecloud-portainer` volume is included in the nightly backup.
