<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

# Toki: ibis sprite study

Static terminal mockup. The sprites use only Braille cells, with no color or background. View at 100% in a monospace font with Braille support. The ground stays at the same row so the jump height is visible.

## Mini · 14 columns × 5 rows

```text
  RUN                JUMP

         ⠠⣦⣶⣦          ⢀⡀   ⠑⣾⣯⣷⣄⡀
     ⢀⣀⣀⡀⢀⣿⡟⠉⠛⠳⡄       ⢈⣮⣛⣶⣶⣤⣿⠃ ⠈⠙⠆
   ⣠⣶⣿⣿⣿⣯⣿⠟           ⠸⠿⢿⣿⣿⣿⠟⠋
     ⠉⢩⠏⢻              ⠈⠉⠁⠒⠁
     ⠤⠃ ⠈⠦⠄
  ──────────────     ──────────────
```

## Slim · 12 columns × 5 rows

```text
  RUN              JUMP

        ⠠⣤⣶⡄         ⢀   ⠑⣿⣿⣦⡀
     ⣀⣀⡀⢠⣿⠋⠙⠳⡄       ⣹⣝⣷⣶⣴⣿  ⠉⠂
   ⣤⣾⣿⣿⣿⣿⠏   ⠈      ⠾⠿⣿⣿⣿⠟⠁
    ⠈⠉⡏⢹             ⠈⠉⠒⠊
    ⠠⠎ ⠈⠦
  ────────────     ────────────
```

## Micro · 10 columns × 4 rows

```text
  RUN            JUMP

       ⢲⣶⣦⡀        ⣄⡀ ⢹⣿⠷⣤⡀
   ⢀⣤⣴⣤⣼⡏⠉⠓⡄      ⣠⣷⣿⣿⣾⠇⠉⠳⡄
   ⠛⠛⢿⢿⠋          ⠉⠝⠻⠝⠁
   ⢀⡴⠋ ⠈⢦
  ──────────     ──────────
```

## Tiny · 12 columns × 4 rows

```text
  RUN              JUMP

        ⠢⣶⣶⣄⡀        ⣠⣀⡀ ⠐⣿⠿⠦⣄
    ⣠⣤⣶⡤⣴⡿⠁⠈⠉⠂      ⣀⣼⣾⣿⣿⣾⠟   ⠑
   ⠛⠛⠻⡿⢿⠋⠁          ⠉⠩⠛⠻⠝⠁
    ⠠⠔ ⠘⠤
  ────────────     ────────────
```

## Compact · 20 columns × 7 rows

```text
  RUN                      JUMP

            ⠤⣀⣄⣤⣤⡀                   ⠁⢮⣷⣿⣿⣆⡀
             ⢹⣿⣿⡿⢷⣶⣄⡀         ⠘⣝⢶⣤⣤⣀⣀ ⢸⣿⡟⠛⠙⠛⠷⣄
      ⢀⣠⡤⣤⢤⣄⣀⣼⣿⠃   ⠉⠳⡄        ⣠⣼⣦⣞⣽⣿⣿⣷⣿⡿     ⠈⠃
    ⣤⣾⣽⣺⣿⡯⢿⣺⣿⡿⠏             ⠠⠿⠿⢿⣿⣿⣿⣿⣿⠿⠛⠁
   ⠈⠉⠉⠙⠛⠛⡟⠛⡟⠉                  ⠒⠚⠋⣭⡤⠋
        ⡴⠁ ⢻⡀
      ⠴⠎    ⠳⠦⠄
  ────────────────────     ────────────────────
```

## Detailed · 27 columns × 9 rows

```text
  RUN                             JUMP

                ⣀⠠⣀⣀⣤⣄⡀                        ⠈⠲⣮⣵⣾⡟⣿⣦
                ⠘⢻⣿⣿⣯⣿⣿⣤⣀             ⠘⣔⢤⣀⡀      ⢸⣿⣿⡿⠿⠿⠿⣷⣦⣄
                 ⢸⣿⣿⠟⠛⠉⠛⠛⠿⣦⡀           ⠘⢦⡙⡿⣿⣿⣶⣶⣦⡀⣼⣿⣿     ⠈⠛⢧
       ⢀⣤⡶⢶⣖⣚⣶⢶⣤⣤⣿⣿⡟      ⠈⠻⡄        ⣀⣠⣶⣿⣿⣮⣵⣚⣿⣿⣿⣿⣿⣿⠃       ⠈⠃
    ⢠⣴⣾⣯⣷⣛⣿⣯⣽⠿⣓⣼⣿⣿⠟⠁                ⡼⠿⠿⣿⣿⣿⣿⣿⣿⣿⣿⣿⠿⠛⠁
    ⠚⠛⠛⠛⠿⠶⢶⣾⣿⠿⣿⠟⠋⠁                     ⠶⣤⠿⠟⢉⡉⢉⡽⠃
           ⡼  ⢻⡀                           ⠈⠙⠋
         ⢠⠞⠁  ⠈⣧
       ⠰⠖⠋     ⠘⠓⠶⠆
  ───────────────────────────     ───────────────────────────
```

The detailed version keeps more of the feather texture from the [welcome mascot](assets/mascot.svg). The compact version gives more room to see approaching obstacles. In the run pose, the beak and head stay steady while the legs alternate. In the jump pose, the wing opens and the feet tuck under the body. These are pose studies, not animation frames yet.

The slim sprite saves two columns compared with the mini sprite without shortening the legs. The tiny sprite loses most of the wing and leg detail.
