<p><a name="banner"><img alt="costa-rica-mcp: datos públicos de Costa Rica para agentes de IA, tomados de las fuentes oficiales. Un servidor MCP independiente, escrito en Go. Una terminal muestra a un agente que busca en el catálogo CABYS y responde 8314100000200, con IVA del 13% y su fuente." src="docs/assets/banner.es.png" width="100%"></a></p>

<div align="center">

[![CI](https://github.com/arielcr/costa-rica-mcp/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/arielcr/costa-rica-mcp/actions/workflows/ci.yml)
[![Versión de Go](https://img.shields.io/github/go-mod/go-version/arielcr/costa-rica-mcp)](go.mod)
[![Go Reference](https://pkg.go.dev/badge/github.com/arielcr/costa-rica-mcp.svg)](https://pkg.go.dev/github.com/arielcr/costa-rica-mcp)
[![Licencia: MIT](https://img.shields.io/github/license/arielcr/costa-rica-mcp)](LICENSE)

  <p>
    <a href="#úselo-sin-instalar-nada">Conectar</a> ·
    <a href="#instálelo-en-su-computadora">Instalar</a> ·
    <a href="#uso">Uso</a> ·
    <a href="#cómo-funciona">Cómo funciona</a> ·
    <a href="#seguridad">Seguridad</a> ·
    <a href="README.md">English</a>
  </p>
</div>

![Se le pide a Claude Code el código CABYS para desarrollo de páginas web. Llama dos veces a este servidor y responde 8314100000200, con IVA del 13% y su fuente](docs/demo.gif)

<sub>Una sesión real de Claude Code con este servidor como única herramienta, grabada con [VHS](https://github.com/charmbracelet/vhs) a partir de [`docs/demo.tape`](docs/demo.tape).</sub>

costa-rica-mcp es un servidor [MCP](https://modelcontextprotocol.io) de código abierto, escrito en Go, que le da a un agente de IA datos públicos oficiales de Costa Rica: el tipo de cambio del dólar, los contribuyentes inscritos en Hacienda, el CABYS (el catálogo oficial de bienes y servicios, con la tarifa de IVA de cada uno), la división territorial y los formatos de identificación. Un agente los necesita para preparar una factura, revisar a un proveedor o convertir un precio.

Cuando el servidor no puede obtener el dato de una fuente, la respuesta es un error y no una suposición. Es un proyecto independiente, sin relación con el BCCR (Banco Central de Costa Rica), el Ministerio de Hacienda ni ninguna institución del Gobierno.

**No hay que instalar nada:** [agregue el servidor público](#úselo-sin-instalar-nada) a Claude con su URL. También puede [instalarlo en su computadora](#instálelo-en-su-computadora), lo que agrega los indicadores del BCCR y el tipo de cambio de fechas pasadas con un token gratuito, o [correr un servidor propio](#correr-el-servidor-por-su-cuenta) para otras personas.

## Qué le puede preguntar

Una pregunta por cada herramienta. En [Uso](#uso) están las herramientas y las respuestas grabadas.

- "¿A cuánto está el dólar hoy?"
- "¿Cuánto suman en colones estas cinco facturas en dólares?"
- "¿Cuál es la tasa básica pasiva hoy?" (solo con el servidor [en su computadora](#instálelo-en-su-computadora) y un token gratuito del BCCR)
- "¿Qué actividades económicas tiene la cédula jurídica 4-000-042149?"
- "¿Qué código CABYS es el desarrollo web?"
- "¿Qué IVA tiene el código 8314100000200?"
- "¿Qué distritos tiene el cantón de Barva?"
- "¿Es válida la cédula 4-000-042149?"

Para probarlo en Claude Code, sin instalar nada:

```sh
claude mcp add --transport http costa-rica https://costa-rica.mcp.arielorozco.com/mcp
claude "¿Cuál es el código CABYS para desarrollo de páginas web?"
```

Con el servidor [en su computadora](#instálelo-en-su-computadora), la primera línea es `claude mcp add costa-rica -- costa-rica-mcp`.

## Úselo sin instalar nada

**Es la forma recomendada.** El servidor es público, y no pide iniciar sesión ni token. Esta es su URL:

```text
https://costa-rica.mcp.arielorozco.com/mcp
```

El servidor público es gratuito y puede estar caído. No tiene:

- **Los indicadores del BCCR** (`get_indicator`).
- **El tipo de cambio de fechas pasadas**, mientras el [histórico de Hacienda esté caído](#fechas-pasadas).

Para tener ambos, [instale el servidor](#instálelo-en-su-computadora) en su computadora, genere un token gratuito en el [sitio de indicadores del BCCR](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/) (Mi perfil, Generar token) y defínalo como [`BCCR_TOKEN`](#token-del-bccr-opcional).

Su registro dice qué herramienta se llamó, y nunca quién la llamó ni qué preguntó. Tiene una sola memoria caché para todos sus usuarios, así que quien se lo proponga puede averiguar que se buscó una cédula, y más o menos cuándo, pero nunca quién la buscó: vea [Logs and privacy](docs/deployment.md#logs-and-privacy) (en inglés).

### En claude.ai

1. En [claude.ai](https://claude.ai), abra **Plugins** y después **Conectores**.
2. Seleccione **Agregar** y después **Agregar conector personalizado**.
3. Pegue `https://costa-rica.mcp.arielorozco.com/mcp` y seleccione **Continuar**.
4. El nombre, "Costa Rica MCP (unofficial)", y la forma de iniciar sesión, **Sin inicio de sesión**, se detectan automáticamente. Seleccione **Agregar**.

Se conecta de inmediato. La [página de ayuda](https://claude.com/docs/connectors/custom/add-unlisted) de Claude tiene los pasos actuales.

<img src="docs/demo-claude-ai.gif" width="640" alt="En claude.ai se le pide a Claude el código CABYS para desarrollo de páginas web. Usa el conector Costa Rica MCP (unofficial) y responde 8314100000200, con IVA del 13% y su fuente">

<sub>Una sesión real de claude.ai con este conector, grabada el 28 de diciembre de 2026. Solo se recortaron el principio y el final, y el encuadre se ajustó a la conversación. El párrafo sobre los clientes en el extranjero es de Claude, y no viene de la fuente.</sub>

### En Claude Code

```sh
claude mcp add --transport http costa-rica https://costa-rica.mcp.arielorozco.com/mcp
```

Esto agrega el servidor al proyecto del directorio actual. Agregue `--scope user` después de `add` para tenerlo en todos sus proyectos.

Después pregunte algo, como "¿A cuánto está el dólar hoy en Costa Rica?".

### Otros clientes MCP

Cualquier cliente que se conecte a servidores MCP remotos por Streamable HTTP puede usar la misma URL, sin iniciar sesión. Estos ejemplos siguen la documentación de cada cliente, y no los hemos probado con este servidor.

**VS Code**, con Copilot, en `~/.copilot/mcp-config.json` ([documentación](https://code.visualstudio.com/docs/agents/reference/mcp-configuration), en inglés):

```json
{
  "mcpServers": {
    "costa-rica": {
      "type": "http",
      "url": "https://costa-rica.mcp.arielorozco.com/mcp",
      "tools": ["*"]
    }
  }
}
```

**Grok Build (antes Cursor)**, en `~/.cursor/mcp.json` ([documentación](https://docs.grok.com/build/agents-window/mcp), en inglés):

```json
{
  "mcpServers": {
    "costa-rica": {
      "url": "https://costa-rica.mcp.arielorozco.com/mcp"
    }
  }
}
```

**ChatGPT:** su [página de ayuda](https://help.openai.com/en/articles/12584461-connecting-custom-mcp-servers-in-chatgpt) (en inglés) tiene los pasos y dice quién puede agregar un servidor.

## Instálelo en su computadora

Lleva algunos pasos más, y agrega:

- **Los indicadores del BCCR y el tipo de cambio de fechas pasadas**, con un [token gratuito del BCCR](#token-del-bccr-opcional).
- **Ningún servidor público de por medio.** El suyo les pregunta directamente a las fuentes, y funciona aunque el público esté caído.

Primero obtenga el programa, de una de estas tres formas, y después agréguelo a [Claude Code](#agréguelo-a-claude-code) o a [Claude Desktop](#agréguelo-a-claude-desktop), que lo inicia por su cuenta. Solo `go install` necesita Go.

### Con Go

Necesita [Go](https://go.dev/dl/) 1.26 o posterior.

```sh
go install github.com/arielcr/costa-rica-mcp/cmd/costa-rica-mcp@latest
```

O desde un clon del repositorio:

```sh
git clone https://github.com/arielcr/costa-rica-mcp.git
cd costa-rica-mcp
go install ./cmd/costa-rica-mcp
```

`go install` deja el binario en `$(go env GOPATH)/bin`, salvo que `GOBIN` esté definida. Ese directorio tiene que estar en su `PATH` para que un cliente encuentre el binario por su nombre. Para comprobarlo:

```sh
costa-rica-mcp version
```

### Homebrew

```sh
brew install arielcr/tap/costa-rica-mcp
```

### Archivos para descargar

La [página de versiones](https://github.com/arielcr/costa-rica-mcp/releases) tiene un archivo para cada sistema y procesador, y un `checksums.txt` para verificarlo. Un nombre como `costa-rica-mcp_0.2.0_linux_amd64.tar.gz` lleva la versión sin la `v`, y los de Windows terminan en `.zip`. Con ese archivo, en Linux:

```sh
sha256sum --ignore-missing -c checksums.txt
tar -xzf costa-rica-mcp_0.2.0_linux_amd64.tar.gz
./costa-rica-mcp version
```

El binario no está firmado, así que macOS bloquea el que se bajó con un navegador hasta que se le quite la marca de cuarentena. La instalación con Homebrew lo hace sola. A mano:

```sh
xattr -dr com.apple.quarantine costa-rica-mcp
```

### Agréguelo a Claude Code

```sh
claude mcp add costa-rica -- costa-rica-mcp
```

Si agregó el servidor público con ese nombre, primero ejecute `claude mcp remove costa-rica`. Con `--scope user` después de `add`, queda en todos sus proyectos.

### Agréguelo a Claude Desktop

Abra el archivo de configuración de la aplicación desde Settings, Developer, Edit Config. Se llama `claude_desktop_config.json` y está en `~/Library/Application Support/Claude/` en macOS y en `%APPDATA%\Claude\` en Windows. Agregue el servidor y reinicie la aplicación:

```json
{
  "mcpServers": {
    "costa-rica": {
      "command": "/ruta/completa/a/costa-rica-mcp"
    }
  }
}
```

Use la ruta completa, porque la aplicación no lee el `PATH` de su terminal. Si su terminal encuentra el binario, este comando muestra la ruta en macOS y Linux:

```sh
command -v costa-rica-mcp
```

En Windows, `where.exe costa-rica-mcp` hace lo mismo. Si no aparece nada, escriba la ruta donde dejó el archivo: `go install` lo pone en `$(go env GOPATH)/bin`, salvo que `GOBIN` esté definida.

En Windows el archivo es `costa-rica-mcp.exe`, y cada `\` de la ruta se escribe `\\` en el JSON.

### Token del BCCR (opcional)

Sin token, el tipo de cambio viene del Ministerio de Hacienda, y [las fechas pasadas no funcionan por ahora](#fechas-pasadas). Con `BCCR_TOKEN` definida, el servidor también le pregunta al BCCR cuando Hacienda no puede responder o todavía no muestra el tipo de cambio de hoy, y tiene una herramienta más, [`get_indicator`](#indicadores-económicos). Para obtener un token gratuito, inicie sesión en el [sitio de indicadores del BCCR](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/), abra Mi perfil y elija Generar token.

En Claude Code (si ya agregó el servidor, primero ejecute `claude mcp remove costa-rica`):

```sh
claude mcp add costa-rica -e BCCR_TOKEN=su-token -- costa-rica-mcp
```

En Claude Desktop:

```json
{
  "mcpServers": {
    "costa-rica": {
      "command": "/ruta/completa/a/costa-rica-mcp",
      "env": {
        "BCCR_TOKEN": "su-token"
      }
    }
  }
}
```

El token queda en el archivo de configuración de ese cliente, como texto sin cifrar. El comando `claude` queda también en el historial de su terminal. El servidor lee el token solo del entorno y nunca lo escribe en los registros.

## Por qué costa-rica-mcp

El autor le hizo tres preguntas a un agente que solo tenía búsqueda web (Claude Opus 5.5 en claude.ai, en diciembre de 2026), y después a un agente con este servidor.

### El tipo de cambio oficial del 16 de marzo de 2026

**Solo con búsqueda web:** noticias con precios de Monex y rangos de los bancos, ninguno de ellos el tipo de cambio de referencia del BCCR, y resultados de Bolivia y República Dominicana para la misma fecha.

**Con este servidor**, ante la pregunta, hecha en inglés, de cuál fue el tipo de cambio oficial del dólar ese día: compra ₡466,60 y venta ₡472,88, del Banco Central de Costa Rica. Para eso hizo falta un token gratuito del BCCR en la computadora del autor, porque el histórico de Hacienda estaba caído. Sin token, el agente recibió un error y no dio ningún número. [Ambas respuestas están más abajo](#get_exchange_rate-y-convert_currency).

### El código CABYS para desarrollo web

**Solo con búsqueda web:** explicaciones generales y códigos de otros servicios, nunca el código que se pidió.

**Con este servidor**, ante la pregunta "¿Cuál es el código CABYS para desarrollo de páginas web?", el agente llamó dos veces al servidor y respondió:

> El código CABYS es **8314100000200**: "Servicios de diseño y desarrollo de tecnologías de información para páginas web", con **IVA del 13 %**.
>
> Si también cobra el alojamiento del sitio, ese servicio tiene su propio código: **8315100000000**, "Servicios de hospedaje (hosting) de sitios web", también con IVA del 13 %.
>
> Fuente: catálogo CABYS del Ministerio de Hacienda (https://api.hacienda.go.cr/docs/), consultado el 26 de diciembre de 2026. La fuente no publica la fecha de actualización del catálogo.

### El contribuyente detrás de la cédula jurídica de una institución pública

**Solo con búsqueda web:** todos los resultados eran de Colombia (DIAN) o de Perú (SUNAT), ninguno de Costa Rica.

**Con este servidor**, se le preguntó si la cédula jurídica 4-000-042149, de una universidad pública, está inscrita en Hacienda y cuáles son sus actividades económicas. La pregunta y la respuesta fueron en inglés; esta es una traducción:

> Sí. 4-000-042149 es la **Universidad de Costa Rica**, y su estado en Hacienda es "Inscrito".
>
> Tiene una actividad económica: **8530.1, Enseñanza universitaria**, activa y principal.
>
> - **Régimen:** Régimen general
> - **Moroso:** no
> - **Omiso:** no
> - **Administración tributaria:** Dirección de Grandes Contribuyentes Nacionales
>
> Fuente: [Ministerio de Hacienda](https://api.hacienda.go.cr/docs/). No publica una fecha para estos datos, y la respuesta puede tener hasta 12 horas de antigüedad.

Las respuestas con este servidor son reales, grabadas con `claude-opus-5-6` y este servidor como única herramienta. Las del CABYS y del contribuyente son del 26 de diciembre de 2026. La redacción es del modelo, así que la suya va a ser distinta. Las traducidas están en su idioma original en el [README en inglés](README.md).

## Uso

Pregunte en español o en inglés. El cliente escoge la herramienta.

| Herramienta | Qué hace | Una pregunta que responde |
|---|---|---|
| `get_exchange_rate` | Tipo de cambio de referencia del dólar, compra y venta: hoy, una fecha o hasta 92 días | "¿A cuánto está el dólar hoy?" |
| `convert_currency` | Convierte hasta 100 montos entre dólares y colones, cada uno con su propia fecha | "¿Cuánto suman en colones estas cinco facturas en dólares?" |
| `get_indicator` | Tres tasas de interés (tasa básica pasiva, tasa de política monetaria y tasa efectiva en dólares) o la inflación interanual. Necesita un [token del BCCR](#token-del-bccr-opcional) | "¿Cuál es la tasa básica pasiva hoy?" |
| `lookup_taxpayer` | Nombre, régimen, situación tributaria y actividades económicas de una identificación en el registro de Hacienda | "¿Qué actividades económicas tiene la cédula jurídica 4-000-042149?" |
| `search_cabys` | Busca por descripción en el catálogo CABYS de bienes y servicios | "¿Qué código CABYS es el desarrollo web?" |
| `get_cabys` | Descripción, tarifa de IVA y categorías de un código CABYS de 13 dígitos | "¿Qué IVA tiene el código 8314100000200?" |
| `find_territory` | Provincias, cantones y distritos, con sus códigos | "¿Qué distritos tiene el cantón de Barva?" |
| `validate_id` | Si una identificación tiene un formato válido, y de qué tipos puede ser | "¿Es válida la cédula 4-000-042149?" |

`validate_id` y `find_territory` funcionan sin conexión. `get_indicator` consulta al BCCR. Las demás consultan a Hacienda, y las de tipo de cambio también pueden consultar al BCCR.

Las respuestas citadas aquí son reales, grabadas el 25 y el 26 de diciembre de 2026 en Claude Code (modelo `claude-opus-5-6`) con este servidor como única herramienta. La redacción es del modelo, así que la suya va a ser distinta.

### `get_exchange_rate` y `convert_currency`

El tipo de cambio de referencia del dólar, y conversiones entre dólares y colones. Las reglas están en [Tipo de cambio](#tipo-de-cambio). Las tres primeras respuestas se dieron sin token del BCCR.

**El tipo de cambio de hoy.** Ante "¿A cuánto está el dólar hoy en Costa Rica?", llamó a `get_exchange_rate`:

> Dólar hoy, 25 de diciembre de 2026:
>
> - **Compra:** ₡444,60
> - **Venta:** ₡451,81
>
> Es el tipo de cambio de referencia del BCCR, publicado por el Ministerio de Hacienda (consultado el 25/12/2026). El precio en la ventanilla de cada banco puede variar.

**Tres facturas en una sola llamada.** Ante "Tengo estas facturas de hoy: F-101 por $1.500,75, F-102 por $320 y F-103 por ₡85.000. ¿Cuánto suman en colones, con el tipo de cambio que pide la ley?", llamó una vez a `convert_currency`. El monto escrito "$1.500,75" le llegó a la herramienta como `1500.75`:

> **Suman ₡907.633,06**, con el tipo de cambio de venta de hoy: ₡451,81 por dólar.
>
> | Factura | Monto | En colones |
> |---|---|---|
> | F-101 | $1.500,75 | ₡678.053,86 |
> | F-102 | $320,00 | ₡144.579,20 |
> | F-103 | ₡85.000,00 | ₡85.000,00 |
> | **Total** | | **₡907.633,06** |
>
> El artículo 15 de la Ley del IVA pide el tipo de cambio de venta de la fecha del hecho generador, que puede no ser la de la factura. Usé hoy para F-101 y F-102. Si la venta o el servicio fue otro día, pasame la fecha y recalculo.
>
> Fuente: tipo de cambio de referencia del BCCR, publicado por el Ministerio de Hacienda, 25/12/2026.

**Una fecha pasada con el histórico de Hacienda caído.** Se le preguntó, en inglés, cuál fue el tipo de cambio oficial del dólar en Costa Rica el 16 de marzo de 2026. Llamó a `get_exchange_rate`, recibió un error dos veces y no dio ningún número. Traducida:

> No pude obtener el tipo de cambio del 16 de marzo de 2026. La fuente, el Ministerio de Hacienda, no dio una respuesta útil en dos intentos. No voy a citar una cifra de memoria, porque podría estar equivocada.
>
> Opciones:
> - **Intentar más tarde:** vuelva a preguntarme, ya que el error dice que se intente de nuevo después.
> - **Usar el banco central (BCCR) como fuente:** si el servidor `costa-rica` corre en su propia computadora, defina un token gratuito del BCCR en `BCCR_TOKEN`.
> - **Revisarlo por su cuenta:** busque el "tipo de cambio de referencia" (compra/venta) de esa fecha en el sitio del BCCR, https://www.bccr.fi.cr.

**La misma pregunta con un token del BCCR.** El histórico de Hacienda seguía caído, así que el servidor le preguntó al BCCR. Traducida:

> Tipo de cambio de referencia del BCCR para el 16 de marzo de 2026, en colones por dólar estadounidense:
>
> - **Compra:** ₡466,60
> - **Venta:** ₡472,88
>
> Fuente: [Banco Central de Costa Rica](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/), tipo de cambio con fecha 2026-03-16.

### `get_indicator`

Existe solo con un [token del BCCR](#token-del-bccr-opcional). Vea [Indicadores económicos](#indicadores-económicos).

**Un indicador económico, con el token.** Ante "¿Cuál fue la inflación interanual de Costa Rica en marzo de 2026?", llamó a `get_indicator`:

> **−2,09 %**: los precios bajaron respecto a marzo de 2025.
>
> Fuente: [Banco Central de Costa Rica](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/), indicador 98407 (variación interanual del IPC), dato al 31 de marzo de 2026, consultado el 26 de diciembre de 2026.

### `lookup_taxpayer`, `search_cabys` y `get_cabys`

`lookup_taxpayer` recibe la identificación como la gente la escribe, con o sin guiones, y busca solo por identificación, no por nombre. `search_cabys` recibe palabras en español y muestra hasta 25 resultados, 10 si no se pide otra cantidad. `get_cabys` recibe un código de 13 dígitos. Arriba hay respuestas grabadas de un [contribuyente](#el-contribuyente-detrás-de-la-cédula-jurídica-de-una-institución-pública) y de una [búsqueda en el CABYS](#el-código-cabys-para-desarrollo-web).

### `find_territory` y `validate_id`

Las dos funcionan sin conexión. `find_territory` recibe un nombre o un código oficial y devuelve cada coincidencia con su ruta completa, 25 como máximo. `validate_id` revisa el formato de una cédula física, una cédula jurídica, un DIMEX o un NITE.

## Tipo de cambio

- **Cuál es.** El tipo de cambio de referencia del BCCR, compra y venta. No es el de la ventanilla de un banco ni el de Monex.
- **Venta, si no se indica otra cosa.** Las conversiones usan el tipo de cambio de venta, salvo que usted pida el de compra. [El artículo 15 de la Ley del IVA](https://www.asamblea.go.cr/sd/Documents/BIBLIOTECADIGITAL/DOCUMENTOS/LEYES/LEY%206826-LEY%20DEL%20IMPUESTO%20SOBRE%20EL%20VALOR%20AGREGADO.pdf) pide el de venta vigente en el momento del hecho generador, que puede no ser el día de la factura. El servidor usa la fecha que usted le dé. Esto no es asesoría fiscal.
- **Los fines de semana y los feriados** tienen su propio tipo de cambio. El servidor nunca mueve una fecha a un día hábil.
- **Hoy.** "Hoy" es la fecha en Costa Rica. Si ninguna fuente muestra todavía el tipo de cambio de hoy, usted recibe el último que se encontró, de 7 días atrás como máximo, con una nota que dice su fecha. Una fecha futura es un error.
- **Una fecha pasada sin tipo de cambio es un error**, nunca el de otro día. El error menciona los publicados más cercanos, hasta 7 días antes o después, si los hay, para que usted escoja uno. En un rango, esa fecha aparece como faltante.
- **Redondeo.** Los montos convertidos se redondean a 2 decimales, y la mitad exacta va hacia arriba. Un total suma los montos ya redondeados. El tipo de cambio nunca se redondea. Un programa de facturación debería tomar el tipo de cambio y calcular sus propias líneas.
- **Los montos** llevan punto para los decimales y no llevan separador de miles. Al modelo se le indica que escriba su "1.500,75" como `1500.75`. Un monto con exactamente tres decimales, como `1.500`, se rechaza, porque puede significar 1500 o 1.50. El error da los dos, para que se envíe el correcto. Tres decimales de verdad se envían como cuatro: `1.1250`. El monto se envía como texto: uno enviado como número de JSON se rechaza, porque se pueden perder ceros en el camino, y los demás se convierten. Revise los montos en la respuesta.

### Fechas pasadas

El servicio de Hacienda para el tipo de cambio histórico ha respondido 503 todas las veces que se probó, la última el 28 de diciembre de 2026. Mientras no funcione, una fecha pasada devuelve un error si no hay un [token del BCCR](#token-del-bccr-opcional). El de hoy funciona, con una posible excepción. El BCCR publica por la tarde el tipo de cambio del día siguiente: si Hacienda empieza a mostrar ese antes de la medianoche, el de hoy falla hasta la medianoche cuando no hay token, salvo que el servidor ya lo tuviera en memoria. El lunes 28 de diciembre de 2026, a las 19:43, todavía no había cambiado. Más tarde en la noche solo se ha revisado en un feriado.

Con un token, el servidor le pregunta al BCCR por esas fechas. El 26 de diciembre de 2026, el BCCR tenía un tipo de cambio para cada uno de los últimos 368 días, fines de semana y feriados incluidos.

## Indicadores económicos

Con un [token del BCCR](#token-del-bccr-opcional), `get_indicator` da cuatro series del BCCR:

| `indicator` | Qué es | Tiene un valor para |
|---|---|---|
| `tasa_basica_pasiva` | Tasa básica pasiva (TBP), en porcentaje | cada día |
| `tasa_politica_monetaria` | Tasa de política monetaria (TPM), en porcentaje | cada día |
| `tasa_efectiva_dolares` | Tasa efectiva en dólares (TED), en porcentaje | cada día |
| `inflacion_interanual` | Variación del índice de precios al consumidor (IPC) en doce meses, en porcentaje | cada mes |

- **Una fecha significa el último valor de ese día o de antes.** El valor mensual de la inflación tiene la fecha del último día del mes. Cuando el valor no es del día que se pidió, o de su mes, el resultado lo dice.
- **Un valor viejo nunca se da como el último.** Busca hasta 7 días atrás para una tasa de interés y 75 para la inflación, y después responde `not_found`. El BCCR reemplaza de vez en cuando una serie por otra, y la anterior sigue respondiendo.
- Un rango tiene hasta 366 días. Los valores se muestran como se publican, y pueden ser negativos. Una fecha futura es un error.

## Fuentes y fechas

| Datos | Fuente |
|---|---|
| Tipo de cambio | El de referencia del BCCR, como lo publica la [API del Ministerio de Hacienda](https://api.hacienda.go.cr/docs/), o el BCCR con su token |
| Indicadores económicos | El [servicio de indicadores del BCCR](https://sdd.bccr.fi.cr/es/IndicadoresEconomicos/), con su token |
| Contribuyentes y CABYS | [API del Ministerio de Hacienda](https://api.hacienda.go.cr/docs/) |
| Formatos de identificación | [Anexos y Estructuras v4.4](https://www.hacienda.go.cr/docs/ANEXOS_Y_ESTRUCTURAS_V4.4.pdf) de Hacienda, actualizado el 2026-04-22 |
| División territorial | [Decreto Ejecutivo 44882-MGP](https://www.imprentanacional.go.cr/pub/2025/01/28/ALCA12_28_01_2025.pdf) (2025-01-28) y las [leyes publicadas el 2025-05-30](https://www.imprentanacional.go.cr/pub/2025/05/30/ALCA69_30_05_2025.pdf), revisados el 2026-12-25: 7 provincias, 84 cantones y 494 distritos |

- Cada resultado nombra su fuente y, salvo el de un contribuyente, dice cuándo se consultó el dato o, si viene incluido en el programa, cuándo se revisó por última vez. Hacienda no da una fecha de publicación para un contribuyente ni para un código CABYS, y el resultado lo dice. Una conversión que no usa ningún tipo de cambio, porque todo está ya en la moneda de destino, no tiene fuente que nombrar.
- Las respuestas se guardan en memoria: los contribuyentes hasta 12 horas, el CABYS 24 y los indicadores 6. Una respuesta guardada conserva su hora de consulta original. La de un contribuyente no lleva hora de consulta, porque la hora revelaría que otra persona había buscado la misma cédula, y cuándo. En su lugar, dice que puede tener hasta 12 horas de antigüedad.
- Un fallo tiene un tipo, como `not_found` (no apareció ese registro) o `source_unavailable` (falló la fuente). Una fuente que omite días en su respuesta sin decirlo puede terminar en un `not_found`. Una llamada que no cumple con el esquema de la herramienta se rechaza, en cambio, con un mensaje de texto simple.

## Correr el servidor por su cuenta

`costa-rica-mcp serve` ofrece las mismas herramientas por Streamable HTTP, en `POST /mcp`, sin sesiones. `GET /healthz` dice que el proceso está activo y no consulta ninguna fuente.

Inicie el servidor. Corre hasta que usted lo detenga:

```sh
costa-rica-mcp serve
```

Después, en otra terminal, conéctele un cliente. Si ya agregó un servidor con el nombre `costa-rica`, primero ejecute `claude mcp remove costa-rica`:

```sh
claude mcp add --transport http costa-rica http://127.0.0.1:8080/mcp
```

**No pide iniciar sesión: cualquiera que llegue a la dirección puede usarlo.** Usa HTTP sin cifrar, así que póngale TLS por delante antes de abrirlo a otras personas.

**Corra una sola instancia.** Los límites de solicitudes a las fuentes, sus pausas y las respuestas guardadas viven en la memoria del proceso. Cada instancia adicional le envía a Hacienda otro tanto de solicitudes, y Hacienda bloquea una IP por 10 minutos si pasa de 10 solicitudes por segundo.

| Opción | Variable | Valor predeterminado | Qué hace |
|---|---|---|---|
| `--addr` | `COSTA_RICA_MCP_ADDR` | `127.0.0.1:8080` | Dónde escucha |
| `--public-host` | `COSTA_RICA_MCP_PUBLIC_HOST` | ninguno | El nombre con el que se llega a él. Con esta opción solo se aceptan ese nombre y los de la propia máquina. Defínala si hay un proxy en la misma máquina: sin ella, las solicitudes que el proxy pasa reciben un 403 |
| `--trusted-proxies` | `COSTA_RICA_MCP_TRUSTED_PROXIES` | `0` | Cuántos proxies hay por delante, para tomar la dirección de cada cliente de `X-Forwarded-For`. Con `0` ese encabezado se ignora |
| `--hacienda-rps` | `COSTA_RICA_MCP_HACIENDA_RPS` | `2` | Solicitudes por segundo a Hacienda: 1 o 2 |
| `--bccr` | `COSTA_RICA_MCP_BCCR` | apagado | Ofrece también los datos del BCCR, con el token de `BCCR_TOKEN`. Úsela solo con la autorización del BCCR |

Una opción tiene prioridad sobre su variable. Sin `--bccr`, `BCCR_TOKEN` se ignora.

Acepta 10 solicitudes por segundo de cada dirección, con ráfagas de 40, y 50 por segundo en total, y por encima de eso responde 429. Detrás de un proxy, defina `--trusted-proxies`, o todos los clientes cuentan como uno, y no deje que nada más llegue al puerto. Una solicitud puede tener hasta 64 KB y tardar hasta 5 segundos en llegar, lleva un solo mensaje y termina en 25 segundos como máximo, o en unos 30 si el cliente no lee la respuesta. Una solicitud que un navegador envía desde otro sitio se rechaza. Al recibir SIGTERM, deja terminar las llamadas en curso.

La imagen `ghcr.io/arielcr/costa-rica-mcp`, para amd64 y arm64, corre este mismo servidor en un contenedor:

```sh
docker run --rm --read-only --cap-drop ALL -p 127.0.0.1:8080:8080 ghcr.io/arielcr/costa-rica-mcp:latest
```

Para ponerlo en internet para otras personas, siga la [guía de despliegue](docs/deployment.md) (en inglés). El servidor público también la sigue.

## Cómo funciona

- Un solo binario de Go, sobre el [SDK oficial de MCP](https://github.com/modelcontextprotocol/go-sdk). Una herramienta que consulta una fuente declara lo que necesita como una interfaz pequeña, y una regla de lint revisa qué paquete puede importar a cuál.
- El tipo de cambio viene de una cadena de fuentes, consultadas en orden. Una fecha pasada recibe su propio tipo de cambio o ninguno.
- Ningún monto ni tipo de cambio se guarda en punto flotante binario. Una prueba falla si encuentra un tipo flotante, un literal flotante o una función conocida que los use en `internal/`.
- Un cliente HTTP por fuente limita, reintenta y pausa las solicitudes que se le hacen. Una caché en memoria guarda lo que respondió.
- `go test ./...` no necesita red. Las pruebas que dependen del tiempo usan un reloj simulado, y un archivo de referencia muestra cualquier cambio en los nombres, las descripciones y los esquemas de las herramientas.

[How it works](docs/how-it-works.md) (en inglés) sigue una pregunta desde el cliente hasta la fuente, y de vuelta.

## Seguridad

- **Solo lectura.** Ninguna herramienta cambia ni escribe nada.
- **Los registros (logs)** van a stderr. Nunca llevan parámetros, resultados, identificaciones, nombres, direcciones IP de los clientes ni tokens. En modo stdio, solo el protocolo escribe en stdout.
- **Las respuestas** nunca llevan su token ni la dirección de una solicitud. La de un contribuyente no dice cuándo se consultó.
- **Límites.** Cada proceso del servidor le envía a Hacienda 2 solicitudes por segundo como máximo, con ráfagas de 4, y al BCCR 1. Ninguna configuración los sube. Después de varios fallos, pausa las solicitudes de ese tipo.

## Limitaciones conocidas

- Las monedas son solo el dólar y el colón.
- `validate_id` revisa solo el formato. No dice si una identificación existe ni de quién es.
- Una cédula jurídica con un dígito de más, como `2100-0042005`, puede pasar por DIMEX: 11 dígitos calzan con uno, y ninguna fuente oficial dice cómo se agrupa un DIMEX.
- Las identificaciones con letras todavía no se pueden consultar: la consulta de Hacienda no las admite.
- Los resultados de una búsqueda en el CABYS vienen en el orden de Hacienda, y el primero puede no ser el correcto.
- La división territorial viene incluida en el binario. Una ley posterior necesita una versión nueva.
- El tipo de cambio de fechas pasadas necesita por ahora un token del BCCR, así que el servidor público no lo tiene: vea [Fechas pasadas](#fechas-pasadas).
- Por stdio, cada sesión de un cliente inicia su propio servidor, que le envía a Hacienda 2 solicitudes por segundo como máximo, con ráfagas de 4. Varias sesiones activas en una misma red se suman, y Hacienda bloquea una IP por 10 minutos si pasa de 10 solicitudes por segundo.
- `get_indicator` tiene solo cuatro series. No se puede pedir otro indicador del BCCR.

## Cómo contribuir

Los reportes de problemas y los pull requests son bienvenidos. El código y las guías están en inglés. [CONTRIBUTING.md](CONTRIBUTING.md) explica los comandos de make, las pruebas y las convenciones, y [Adding a tool](docs/adding-a-tool.md) recorre un cambio paso a paso. El [diseño](docs/specs/2026-12-25-costa-rica-mcp-design.md) tiene las razones y es el documento de referencia, el [plan](docs/plans/2026-12-25-costa-rica-mcp-plan.md) tiene el orden del trabajo, y los cambios están en el [changelog](CHANGELOG.md).

## Proyectos relacionados

| Proyecto | Qué cubre | Diferencia |
|---|---|---|
| [mcp-hacienda-cr](https://github.com/jmnzcn/mcp-hacienda-cr) | Tipo de cambio de hoy (dólar y euro), contribuyentes, CABYS, exoneraciones, revisión del XML de una factura electrónica | Funciona por stdio, desde npm. Licencia PolyForm Noncommercial |
| [ticorates](https://github.com/jonach1998/ticorates) | Tipos de cambio del BCCR en 43 monedas, con histórico y conversión | Solo tipo de cambio. Servidor remoto sin token, servidor local y API REST. MIT |
| [hacienda-cr](https://github.com/DojoCodingLabs/hacienda-cr) | Factura electrónica: SDK, CLI y servidor MCP | Complementario: este servidor no hace facturas. MIT |

costa-rica-mcp es un solo binario con licencia MIT. También tiene herramientas para la división territorial y los formatos de identificación, y sus resultados nombran su [fuente](#fuentes-y-fechas).

## Licencia

[MIT](LICENSE)
