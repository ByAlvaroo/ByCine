# ByCine

Tu videoteca en tu propio ordenador: películas y series ordenadas, con ficha y reparto, para verlas en el móvil, el iPad o el ordenador.

**[Página web](https://byalvaroo.github.io/ByCine/)** · **[Descargar para Windows](https://github.com/ByAlvaroo/ByCine/releases/latest/download/ByCine.zip)**

![Ficha de una película en ByCine](https://byalvaroo.github.io/ByCine/ordenador.jpg)

## Qué hay en cada carpeta

| Carpeta | Qué es |
|---|---|
| `programa/` | El programa de Windows (Go) con su web dentro, en `programa/web/` |
| `.github/workflows/` | Compila `ByCine.zip` y lo publica en Releases con cada cambio del programa |

La página web de presentación está en la rama [`gh-pages`](https://github.com/ByAlvaroo/ByCine/tree/gh-pages): lo que subas a esa rama se publica solo.

Para sacar una versión nueva del programa, cambia `const version` en `programa/api.go` y sube el cambio.

## Compilar a mano

```
bash programa/empaqueta.sh
```

Necesita Go, Node y Python. Deja el resultado en `sale/ByCine.zip`.

## Créditos

Datos y carteles de [TMDB](https://www.themoviedb.org/). Este producto usa la API de TMDB, pero no está avalado ni certificado por TMDB. Vídeo con [FFmpeg](https://ffmpeg.org/) (GPL), compilado por gyan.dev. Reproducción con [hls.js](https://github.com/video-dev/hls.js) (Apache 2.0). Letra Sofia Sans (OFL).

HECHO POR @BYALVARO__
