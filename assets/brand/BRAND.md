# Identidad visual SOPTRAZ

## Concepto

La marca utiliza una **S geométrica construida como pista de circuito**, contenida en un marco hexagonal técnico de esquinas redondeadas. El recorrido representa sistema, señal, diagnóstico y conexión. Los nodos marcan puntos observables y rutas de análisis; el marco da la idea de una herramienta contenida y confiable.

La identidad es propia de SOPTRAZ. No reutiliza símbolos, paleta ni recursos comerciales de otros proyectos.

## Paleta de marca

| Token | Hex | Uso |
|---|---|---|
| Grafito profundo | `#14243A` | Fondo del símbolo, navegación y encabezados |
| Azul señal | `#2586E8` | Acción, diagnóstico y recorrido principal |
| Cian | `#22D3C5` | Nodos, señal y acento |
| Azul cielo | `#38BDF8` | Inicio del trazo y detalles |
| Azul marco | `#294B6C` | Línea de contención |
| Texto técnico | `#172536` | Texto principal |
| Azul pizarra | `#53677F` | Descriptores y metadatos |

Los estados de salud y colección (correcto, parcial, crítico, no soportado/desconocido) son colores semánticos de la interfaz. No deben confundirse con los colores de identidad.

## Archivos maestros

- `logo-horizontal.svg`: marca principal para README, documentación y encabezados de escritorio.
- `mark.svg`: símbolo cuadrado para icono de aplicación, favicon y pendrive.
- `logo-mono-light.svg`: variante para fondos oscuros.
- `BRAND.md`: guía y criterios de uso.

SVG es la fuente vectorial maestra. PNG, ICO e ICNS deben exportarse desde los SVG originales para cada instalador; no convertir un PNG pequeño en el origen de nuevos tamaños. La publicación de los instaladores debe incluir su icono dentro de la matriz nativa de cada sistema.

## Área de protección y tamaños

Mantener un margen mínimo de un octavo del ancho del símbolo alrededor de la marca. No deformar, inclinar ni recolorear el recorrido. Para tamaños inferiores a 32 px utilizar solamente `mark.svg`, sin descriptor ni logotipo horizontal.

## Uso recomendado

- Fondo claro: `logo-horizontal.svg`.
- Fondo oscuro: `logo-mono-light.svg` o `mark.svg`.
- Iconos de escritorio y USB: `mark.svg`.
- Documentación técnica: logotipo horizontal, sin competir visualmente con el título del contenido.
